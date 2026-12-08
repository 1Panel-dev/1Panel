package service

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/google/uuid"
)

const (
	ClusterRestoreWorkDir      = ".1panel-restore-active"
	ClusterUpgradeRecoveryFile = ".1panel-upgrade-recovery"
)

func GuardClusterRestore(install model.AppInstall) error {
	_, err := os.Lstat(filepath.Join(install.GetPath(), ClusterRestoreWorkDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return buserr.New("TaskIsExecuting")
}

func guardClusterStart(install model.AppInstall) error {
	if err := GuardClusterRestoreComplete(install); err != nil {
		return err
	}
	return GuardClusterUpgradeRecovery(install)
}

func GuardClusterRestoreComplete(install model.AppInstall) error {
	if install.RestorePending {
		return buserr.New("ErrClusterRestoreIncomplete")
	}
	return nil
}

func GuardClusterUpgradeRecovery(install model.AppInstall) error {
	_, err := os.Lstat(filepath.Join(install.GetPath(), ClusterUpgradeRecoveryFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return buserr.New("ErrClusterUpgradeRecoveryRequired")
}

func ReadClusterUpgradeRecovery(install model.AppInstall) (required bool, taskID string) {
	const markerSize = 2 * (36 + 1)
	dir := install.GetPath()
	info, err := os.Lstat(filepath.Join(dir, ClusterUpgradeRecoveryFile))
	if errors.Is(err, os.ErrNotExist) {
		return false, ""
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() != markerSize {
		return true, ""
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return true, ""
	}
	defer root.Close()
	file, err := root.Open(ClusterUpgradeRecoveryFile)
	if err != nil {
		return true, ""
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, markerSize+1))
	if err != nil || len(content) != markerSize {
		return true, ""
	}
	_, parent, _ := strings.Cut(string(content), "\n")
	taskID, _ = strings.CutSuffix(parent, "\n")
	id, err := uuid.Parse(taskID)
	if err != nil || id == uuid.Nil || id.String() != taskID {
		return true, ""
	}
	return true, taskID
}
