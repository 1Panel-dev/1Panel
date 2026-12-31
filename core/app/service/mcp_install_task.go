package service

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/core/app/dto"
	"github.com/1Panel-dev/1Panel/core/app/model"
	"github.com/1Panel-dev/1Panel/core/app/repo"
	"github.com/1Panel-dev/1Panel/core/app/task"
	"github.com/1Panel-dev/1Panel/core/constant"
	"github.com/1Panel-dev/1Panel/core/global"
	"github.com/1Panel-dev/1Panel/core/i18n"
	contract "github.com/1Panel-dev/1Panel/core/utils/mcp"
	"github.com/1Panel-dev/1Panel/core/utils/mcpruntime"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func (s *MCPRuntimeService) SubmitInstall(ctx context.Context, req dto.MCPRuntimeInstall) (dto.MCPRuntimeInstallTask, error) {
	if !mcpInstalling.CompareAndSwap(false, true) {
		return dto.MCPRuntimeInstallTask{}, contract.Conflict("installation_running", "An MCP installation is already running")
	}
	if !mcpRuntimeMutation.TryLock() {
		mcpInstalling.Store(false)
		return dto.MCPRuntimeInstallTask{}, contract.Conflict("service_operation_running", "An MCP service operation is already running")
	}
	accepted := false
	defer func() {
		if !accepted {
			mcpInstalling.Store(false)
			mcpRuntimeMutation.Unlock()
		}
	}()
	if err := ctx.Err(); err != nil {
		return dto.MCPRuntimeInstallTask{}, err
	}
	plan, err := s.prepareInstall(ctx, req)
	if err != nil {
		return dto.MCPRuntimeInstallTask{}, err
	}
	if req.Website != nil {
		website := *req.Website
		domain, err := normalizeMCPWebsiteDomain(website.Domain)
		if err != nil {
			return dto.MCPRuntimeInstallTask{}, contract.Invalid()
		}
		parsed, _ := url.Parse("http://" + domain)
		if net.ParseIP(parsed.Hostname()) != nil || website.EnableSSL != (website.SSLID != 0) {
			return dto.MCPRuntimeInstallTask{}, contract.Invalid()
		}
		row, err := s.websiteSetting(ctx)
		if err != nil {
			return dto.MCPRuntimeInstallTask{}, err
		}
		operation, err := decodeMCPWebsiteOperation(row.WebsiteOperation)
		if err != nil {
			return dto.MCPRuntimeInstallTask{}, err
		}
		// Completed operations remain for request replay after a binding is gone.
		unbound := operation == nil ||
			operation.Operation == "unbind" && operation.State == "succeeded" ||
			operation.Operation == "bind" && operation.State == "failed"
		if row.WebsiteID != 0 || row.WebsiteBindingID != "" || operation != nil && operation.State == "pending" {
			return dto.MCPRuntimeInstallTask{}, contract.Conflict("website_configuration_exists", "Review the existing MCP website configuration before installation")
		}
		if !unbound {
			return dto.MCPRuntimeInstallTask{}, contract.Conflict("website_state_unconfirmed", "MCP website state could not be confirmed")
		}
		website.Domain = domain
		req.Website = &website
	}
	installation, err := task.NewTaskWithOps("1Panel MCP", task.TaskInstall, task.TaskScopePanelMCP, "", 0)
	if err != nil {
		return dto.MCPRuntimeInstallTask{}, err
	}
	if err := repo.NewITaskRepo().Save(ctx, installation.Task); err != nil {
		installation.Close()
		installation.DeleteLogFile()
		return dto.MCPRuntimeInstallTask{}, err
	}
	installation.AddSubTaskWithContext(i18n.GetMsgByKey("MCPInstallPrepare"), func(ctx context.Context, t *task.Task) (resultErr error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				resultErr = errors.New(i18n.GetMsgByKey("MCPInstallFailed"))
			}
		}()
		return s.executeInstallTask(ctx, plan, req.Website, t)
	}, nil, 0, mcpruntime.DockerInstallTimeout)
	accepted = true
	go func() {
		defer mcpRuntimeMutation.Unlock()
		defer mcpInstalling.Store(false)
		defer installation.Close()
		if err := installation.Execute(); err != nil {
			if installation.Task.Status == constant.StatusExecuting {
				installation.Task.Status = constant.StatusFailed
				installation.Task.ErrorMsg = i18n.GetMsgByKey("MCPInstallFailed")
				installation.Task.EndAt = time.Now()
			}
			if global.LOG != nil {
				global.LOG.Errorf("MCP installation task %s failed: %v", installation.TaskID, err)
			}
		}
		if err := repo.NewITaskRepo().Update(context.Background(), installation.Task); err != nil && global.LOG != nil {
			global.LOG.Errorf("MCP installation task %s status could not be saved: %v", installation.TaskID, err)
		}
	}()
	return dto.MCPRuntimeInstallTask{TaskID: installation.TaskID}, nil
}

func (s *MCPRuntimeService) executeInstallTask(ctx context.Context, plan mcpRuntimeInstallPlan, website *dto.MCPRuntimeInstallWebsite, t *task.Task) error {
	report := mcpInstallProgressLogger(t)
	ctx = mcpruntime.WithProgress(ctx, report)
	installCtx := ctx
	if deadline, ok := ctx.Deadline(); ok && website != nil {
		// Leave time for website binding and task finalization within the same hour.
		var cancel context.CancelFunc
		installCtx, cancel = context.WithDeadline(ctx, deadline.Add(-2*time.Minute))
		defer cancel()
	}
	if err := s.install(installCtx, plan); err != nil {
		return safeMCPInstallTaskError(err)
	}
	if website == nil {
		return nil
	}
	t.Log(i18n.GetMsgByKey("MCPInstallBindWebsite"))
	websiteCtx, websiteCancel := context.WithTimeout(ctx, 90*time.Second)
	defer websiteCancel()
	settings, err := s.settings(websiteCtx)
	if err == nil {
		_, err = s.mutateWebsiteLocked(websiteCtx, dto.MCPWebsitePendingRequest{
			Operation: "bind", RequestID: uuid.NewString(), Domain: website.Domain,
			EnableSSL: website.EnableSSL, SSLID: website.SSLID,
		}, settings.Revision)
	}
	if err != nil {
		t.Log(i18n.GetMsgByKey("MCPInstallWebsiteFailed"))
		return errors.New(i18n.GetMsgByKey("MCPInstallWebsiteFailed"))
	}
	return nil
}

func safeMCPInstallTaskError(err error) error {
	var recovery *mcpRuntimeRecoveryError
	if errors.As(err, &recovery) {
		return errors.New(i18n.GetMsgByKey("MCPInstallRecoveryFailed"))
	}
	var operation *mcpruntime.OperationError
	if errors.As(err, &operation) {
		return operation
	}
	if errors.Is(err, ErrMCPSettingsRevision) {
		return errors.New(i18n.GetMsgByKey("ErrMCPSettingsChanged"))
	}
	var known *contract.Error
	if errors.As(err, &known) && known.ManagementReason == "mcp_version_unavailable" {
		return errors.New(i18n.GetMsgByKey("ErrMCPAppVersionUnavailable"))
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return errors.New(i18n.GetMsgByKey("MCPInstallFailed"))
}

func mcpInstallProgressLogger(t *task.Task) func(mcpruntime.Progress) {
	var mu sync.Mutex
	var validationLogged bool
	last := make(map[string]time.Time)
	return func(progress mcpruntime.Progress) {
		mu.Lock()
		defer mu.Unlock()
		switch progress.Status {
		case "verifying_image", "verified_image", "catalog":
			if !validationLogged {
				validationLogged = true
				t.Log(i18n.GetMsgByKey("MCPInstallVerifyImage"))
			}
			return
		}
		key := progress.Status + ":" + progress.ID
		now := time.Now()
		if (progress.Status == "downloading" || progress.Status == "extracting") &&
			(progress.Total == 0 || progress.Current != progress.Total) && now.Sub(last[key]) < time.Second {
			return
		}
		last[key] = now
		stage := map[string]string{
			"snapshot": "MCPInstallPrepare", "checking_image": "MCPInstallPullImage",
			"local_image": "MCPInstallLocalImage", "starting": "MCPInstallStarting",
			"saving": "MCPInstallSaving", "installed": "MCPInstallCompleted", "rollback": "MCPInstallRollback",
			"cleanup": "MCPInstallCleanup", "cleanup_complete": "MCPInstallOldContainerRemoved",
			"old_image_removed": "MCPInstallOldImageRemoved", "old_image_kept": "MCPInstallOldImageKept",
			"old_image_retained": "MCPInstallOldImageRetained", "cleanup_skipped": "MCPInstallCleanupSkipped",
			"cleanup_failed":  "MCPInstallCleanupFailed",
			"recovery_failed": "MCPInstallRecoveryFailed",
		}[progress.Status]
		if stage != "" {
			t.Log(i18n.GetMsgByKey(stage))
			return
		}
		message := map[string]string{
			"pulling": "Pulling fs layer", "waiting": "Waiting", "downloading": "Downloading",
			"extracting": "Extracting", "verifying_checksum": "Verifying Checksum",
			"download_complete": "Download complete", "pull_complete": "Pull complete", "already_exists": "Already exists",
		}[progress.Status]
		if message == "" {
			return
		}
		if progress.ID != "" {
			message = progress.ID + ": " + message
		}
		if progress.Total > 0 {
			message += fmt.Sprintf(" %d/%d bytes (%.0f%%)", progress.Current, progress.Total, 100*float64(progress.Current)/float64(progress.Total))
		} else if progress.Current > 0 {
			message += fmt.Sprintf(" %d bytes", progress.Current)
		}
		t.Log(message)
	}
}

func (s *MCPRuntimeService) InstallationTask(ctx context.Context) (string, bool, error) {
	var latest model.Task
	err := global.TaskDB.WithContext(ctx).Where("type = ?", task.TaskScopePanelMCP).Order("created_at DESC").First(&latest).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	return latest.ID, latest.Status == constant.StatusExecuting, err
}

func (s *MCPRuntimeService) RecoverInstallationTasks(processStartedAt time.Time) error {
	return global.TaskDB.Model(&model.Task{}).Where("type = ? AND status = ? AND created_at < ?", task.TaskScopePanelMCP, constant.StatusExecuting, processStartedAt).
		Updates(map[string]any{"status": constant.StatusFailed, "error_msg": i18n.GetMsgByKey("MCPInstallInterrupted"), "end_at": time.Now()}).Error
}
