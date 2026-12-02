package business

import (
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/dto/request"
	"github.com/1Panel-dev/1Panel/agent/app/service"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/common"
)

func Init() {
	go syncApp()
	go syncInstalledApp()
	go syncRuntime()
	go syncSSL()
	go syncTask()
	go initAcmeAccount()
	go checkDockerCompose()
}

func syncApp() {
	if global.CONF.Base.IsOffline {
		return
	}
	setting, err := service.NewISettingService().GetSettingInfo()
	if err == nil && setting.AppStoreSyncStatus == constant.StatusSyncing {
		_ = service.NewISettingService().Update("AppStoreSyncStatus", constant.StatusSyncSuccess)
	}
	if err := service.NewIAppService().SyncAppListFromRemote(""); err != nil {
		global.LOG.Errorf("App Store synchronization failed")
		return
	}
}

func syncInstalledApp() {
	if err := service.NewIAppInstalledService().SyncAll(true); err != nil {
		global.LOG.Errorf("sync installed app error: %s", err.Error())
	}
	// Retry only while an upgrade is pending. This also picks up OpenResty
	// containers started outside the panel after the agent was upgraded.
	var previous string
	for {
		err := service.MigrateWebsitePathAuth()
		if err == nil {
			return
		}
		if message := err.Error(); message != previous {
			global.LOG.Warnf("Website path authentication migration pending: %v", err)
			previous = message
		}
		time.Sleep(time.Minute)
	}
}

func syncRuntime() {
	if err := service.NewRuntimeService().SyncForRestart(); err != nil {
		global.LOG.Errorf("sync runtime status error : %s", err.Error())
	}
}

func syncSSL() {
	if err := service.NewIWebsiteSSLService().SyncForRestart(); err != nil {
		global.LOG.Errorf("sync ssl status error : %s", err.Error())
	}
}

func syncTask() {
	if err := service.NewITaskService().SyncForRestart(); err != nil {
		global.LOG.Errorf("sync task status error : %s", err.Error())
	}
}

func initAcmeAccount() {
	acmeAccountService := service.NewIWebsiteAcmeAccountService()
	search := dto.PageInfo{
		Page:     1,
		PageSize: 10,
	}
	count, _, _ := acmeAccountService.Page(search)
	if count == 0 {
		createAcmeAccount := request.WebsiteAcmeAccountCreate{
			Email:   "acme@1paneldev.com",
			Type:    "letsencrypt",
			KeyType: "RSA2048",
		}
		systemProxy, _ := service.NewISettingService().GetSystemProxy()
		if systemProxy.URL != "" {
			createAcmeAccount.UseProxy = true
		}
		if _, err := acmeAccountService.Create(createAcmeAccount); err != nil {
			global.LOG.Warningf("create acme account error: %s", err.Error())
		}
	}
}

func checkDockerCompose() {
	dockerComposeCmd := common.GetDockerComposeCommand()
	if dockerComposeCmd == "" {
		global.LOG.Errorf("Docker Compose command not found, please install Docker Compose Plugin")
		return
	}
	global.CONF.DockerConfig.Command = dockerComposeCmd
	if err := service.NewISettingService().Update("DockerComposeCommand", dockerComposeCmd); err != nil {
		global.LOG.Errorf("update docker compose command error: %s", err.Error())
		return
	}
}
