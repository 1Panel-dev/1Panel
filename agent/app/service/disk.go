package service

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"

	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/dto/response"
)

type DiskService struct{}

type PartitionDependencies struct {
	Installed bool `json:"installed"`
}

type IDiskService interface {
	GetPartitionDependencies() PartitionDependencies
	GetCompleteDiskInfo() (*response.CompleteDiskInfo, error)
	PartitionDisk(req request.DiskPartitionRequest) (string, error)
	MountDisk(req request.DiskMountRequest) error
	UnmountDisk(req request.DiskUnmountRequest) error
}

func NewIDiskService() IDiskService {
	return &DiskService{}
}

func partitionToolsAvailable() bool {
	return cmd.Which("parted") && cmd.Which("partprobe")
}

func (s *DiskService) GetPartitionDependencies() PartitionDependencies {
	return PartitionDependencies{Installed: partitionToolsAvailable()}
}

func (s *DiskService) GetCompleteDiskInfo() (*response.CompleteDiskInfo, error) {
	var diskInfos []response.DiskBasicInfo
	cmdMgr := cmd.NewCommandMgr(cmd.WithTimeout(20 * time.Second))
	output, err := cmdMgr.RunWithStdout("lsblk", "-J", "-o", "NAME,SIZE,TYPE,MOUNTPOINT,FSTYPE,MODEL,SERIAL,TRAN,ROTA")
	if err == nil {
		diskInfos, err = parseLsblkJsonOutput(output)
		if err == nil {
			result := organizeDiskInfo(diskInfos)
			return &result, nil
		}
	}
	output, err = cmdMgr.RunWithStdout("lsblk", "-P", "-o", "NAME,SIZE,TYPE,MOUNTPOINT,FSTYPE,MODEL,SERIAL,TRAN,ROTA")
	if err != nil {
		return nil, fmt.Errorf("failed to run lsblk command: %v", err)
	}
	diskInfos, err = parseLsblkOutput(output)
	if err != nil {
		return nil, fmt.Errorf("failed to parse lsblk output: %v", err)
	}
	result := organizeDiskInfo(diskInfos)
	return &result, nil
}

func (s *DiskService) PartitionDisk(req request.DiskPartitionRequest) (string, error) {
	if cmd.CheckIllegal(req.Device, req.Filesystem, req.MountPoint, req.Label) {
		return "", buserr.New("ErrCmdIllegal")
	}
	if !strings.HasPrefix("/dev", req.Device) {
		req.Device = "/dev/" + req.Device
	}
	if !deviceExists(req.Device) {
		return "", buserr.WithName("DeviceNotFound", req.Device)
	}

	if isDeviceMounted(req.Device) {
		return "", buserr.WithName("DeviceIsMounted", req.Device)
	}

	if !partitionToolsAvailable() {
		return "", buserr.New("PartedNotFound")
	}
	cmdMgr := cmd.NewCommandMgr(cmd.WithTimeout(10 * time.Second))
	if err := cmdMgr.Run("partprobe", req.Device); err != nil {
		return "", buserr.WithErr("PartitionDiskErr", err)
	}

	if err := cmdMgr.Run("parted", "-s", req.Device, "mklabel", "gpt"); err != nil {
		return "", buserr.WithErr("PartitionDiskErr", err)
	}

	if err := cmdMgr.Run("parted", "-s", req.Device, "mkpart", "primary", "1MiB", "100%"); err != nil {
		return "", buserr.WithErr("PartitionDiskErr", err)
	}

	if err := cmdMgr.Run("partprobe", req.Device); err != nil {
		return "", buserr.WithErr("PartitionDiskErr", err)
	}
	partition := req.Device + "1"

	formatReq := dto.DiskFormatRequest{
		Device:     partition,
		Filesystem: req.Filesystem,
		Label:      req.Label,
	}
	if err := formatDisk(formatReq); err != nil {
		return "", buserr.WithErr("FormatDiskErr", err)
	}

	if req.MountPoint != "" {
		mountReq := request.DiskMountRequest{
			Device:     partition,
			MountPoint: req.MountPoint,
			AutoMount:  req.AutoMount,
		}
		if err := s.MountDisk(mountReq); err != nil {
			return "", err
		}
	}

	return partition, nil
}

func (s *DiskService) MountDisk(req request.DiskMountRequest) error {
	if cmd.CheckIllegal(req.Device, req.MountPoint) {
		return buserr.New("ErrCmdIllegal")
	}
	if !deviceExists(req.Device) {
		return buserr.WithName("DeviceNotFound", req.Device)
	}

	if err := os.MkdirAll(req.MountPoint, 0755); err != nil {
		return err
	}

	// A missing signature does not imply that the device is safe to format.
	fsType, probeErr := getFilesystemType(req.Device)
	if probeErr != nil {
		global.LOG.Warnf("blkid failed for %q, trying automatic mount at %q: %v", req.Device, req.MountPoint, probeErr)
	} else if fsType == "" {
		global.LOG.Warnf("blkid detected no filesystem on %q, trying automatic mount at %q", req.Device, req.MountPoint)
	}

	cmdMgr := cmd.NewCommandMgr(cmd.WithTimeout(1 * time.Minute))
	if err := cmdMgr.Run("mount", "--", req.Device, req.MountPoint); err != nil {
		global.LOG.Errorf("automatic mount of %q at %q failed (blkid type=%q): %v", req.Device, req.MountPoint, fsType, err)
		if fsType == "" {
			return buserr.New("DiskFilesystemUnknown")
		}
		return buserr.WithName("DiskFilesystemMountFailed", fsType)
	}
	if req.AutoMount {
		if err := addToFstab(req.Device, req.MountPoint, req.NoFail); err != nil {
			global.LOG.Errorf("mounted %q at %q but failed to update /etc/fstab: %v", req.Device, req.MountPoint, err)
			return buserr.New("DiskAutoMountConfigFailed")
		}
	}

	return nil
}

func (s *DiskService) UnmountDisk(req request.DiskUnmountRequest) error {
	if cmd.CheckIllegal(req.MountPoint) {
		return buserr.New("ErrCmdIllegal")
	}
	if !isPointMounted(req.MountPoint) {
		return buserr.New("MountDiskErr")
	}
	if err := cmd.NewCommandMgr(cmd.WithTimeout(20*time.Second)).Run("umount", "-f", req.MountPoint); err != nil {
		return buserr.WithErr("MountDiskErr", err)
	}
	if err := removeFromFstab(req.MountPoint); err != nil {
		global.LOG.Errorf("remove %s mountPoint err: %v", req.MountPoint, err)
	}
	return nil
}
