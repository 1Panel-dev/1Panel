package service

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/response"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
	"github.com/1Panel-dev/1Panel/agent/utils/mcpruntime"
	"github.com/1Panel-dev/1Panel/agent/utils/psutil"
	"gorm.io/gorm"
)

func isPanelMCPApp(app model.App) bool {
	return app.Key == constant.AppPanelMCP ||
		(app.IsLocalApp() && app.Key == constant.AppResourceLocal+constant.AppPanelMCP)
}

func (a AppService) PanelMCPVersions(ctx context.Context, version string) (response.MCPAppVersions, error) {
	host, err := psutil.HOST.GetHostInfo(false)
	if err != nil {
		return response.MCPAppVersions{}, err
	}
	return a.panelMCPVersions(ctx, host.KernelArch, version)
}

func (a AppService) panelMCPVersions(ctx context.Context, arch, version string) (response.MCPAppVersions, error) {
	result := response.MCPAppVersions{Versions: []response.MCPAppVersion{}}
	err := repo.DBWithContext(ctx).Transaction(func(tx *gorm.DB) error {
		withTx := func(*gorm.DB) *gorm.DB { return tx }
		app, err := appRepo.GetFirst(withTx, appRepo.WithKey(constant.AppPanelMCP), appRepo.WithResource(constant.AppResourceRemote), repo.WithAvailableAppStatus())
		if errors.Is(err, gorm.ErrRecordNotFound) {
			result.Reason = "catalog_unavailable"
			return nil
		}
		if err != nil {
			return err
		}

		options := []repo.DBOption{withTx, appDetailRepo.WithAppId(app.ID), repo.WithAvailableAppStatus()}
		result.Reason = "no_compatible_versions"
		if version != "" {
			result.Reason = "version_unavailable"
			options = append(options, appDetailRepo.WithVersion(version))
		}
		hostArch := mcpAppArchitecture(arch)
		if hostArch == "" || !slices.ContainsFunc(strings.Split(app.Architectures, ","), func(value string) bool {
			return mcpAppArchitecture(strings.TrimSpace(value)) == hostArch
		}) {
			return nil
		}
		details, err := appDetailRepo.GetBy(options...)
		if err != nil || len(details) == 0 {
			return err
		}
		txCtx := context.WithValue(ctx, constant.DB, tx)
		panel, err := settingRepo.GetWithContext(txCtx, settingRepo.WithByKey("SystemVersion"))
		if err != nil {
			return err
		}
		// The panel itself may be a prerelease or an LTS build.
		panelVersion := strings.TrimPrefix(panel.Value, "v")
		if len(panel.Value) > 128 || global.VALID.Var(panelVersion, "semver") != nil {
			return errors.New("MCP catalog: invalid panel version")
		}

		for _, detail := range details {
			image := mcpAppVersionImage(detail, panelVersion)
			if image != "" {
				result.Versions = append(result.Versions, response.MCPAppVersion{Version: detail.Version, Image: image})
			}
		}
		if len(result.Versions) > 0 {
			result.Reason = ""
		}
		return nil
	})
	sort.Slice(result.Versions, func(i, j int) bool {
		return common.CompareVersion(result.Versions[i].Version, result.Versions[j].Version)
	})
	return result, err
}

func mcpAppVersionImage(detail model.AppDetail, panelVersion string) string {
	if !isMCPStableVersion(detail.Version) {
		return ""
	}
	var form dto.AppForm
	if json.Unmarshal([]byte(detail.Params), &form) != nil || form.SupportVersion <= 0 ||
		appVersionRequiresNewerPanel(form.SupportVersion, panelVersion) {
		return ""
	}
	image := "docker.io/" + mcpruntime.ImageRepository + ":v" + strings.TrimPrefix(detail.Version, "v")
	if mcpruntime.ValidateImage(image) != nil {
		return ""
	}
	return image
}

func isMCPStableVersion(version string) bool {
	version = strings.TrimPrefix(version, "v")
	if len(version) > 63 || strings.Count(version, ".") != 2 {
		return false
	}
	// Require canonical decimal components that the common comparator can parse.
	for part := range strings.SplitSeq(version, ".") {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || strconv.Itoa(n) != part {
			return false
		}
	}
	return true
}

func mcpAppArchitecture(value string) string {
	switch value {
	case "x86_64":
		return "amd64"
	case "aarch64", "arm64/v8":
		return "arm64"
	case "armv7", "armv7l":
		return "arm/v7"
	case "armv6", "armv6l":
		return "arm/v6"
	case "i386", "i686":
		return "386"
	default:
		return value
	}
}
