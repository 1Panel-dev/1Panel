package alert_push

import (
	"strconv"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	alertUtil "github.com/1Panel-dev/1Panel/agent/utils/alert"
	"github.com/1Panel-dev/1Panel/agent/utils/xpack"
	"github.com/jinzhu/copier"
)

func PushAlert(pushAlert dto.PushAlert) error {
	if !alertUtil.CheckSendTimeRange(alertUtil.GetCronJobType(pushAlert.AlertType)) {
		return nil
	}

	alertRepo := repo.NewIAlertRepo()
	alertInfo, err := alertRepo.Get(alertRepo.WithByType(pushAlert.AlertType), alertRepo.WithByProject(strconv.Itoa(int(pushAlert.EntryID))), repo.WithByStatus(constant.AlertEnable))
	if err != nil {
		return err
	}
	var alert dto.AlertDTO
	_ = copier.Copy(&alert, &alertInfo)
	if alertUtil.GetCronJobType(pushAlert.AlertType) == "cronJob" && !alertUtil.MatchCronJobAlertResult(alert.AdvancedParams, pushAlert.Result) {
		return nil
	}

	methods := strings.Split(alert.Method, ",")
	for _, m := range methods {
		m = strings.TrimSpace(m)
		if configId, err := strconv.ParseUint(m, 10, 64); err == nil {
			pushByConfigId(alertRepo, alert, pushAlert, uint(configId))
		} else {
			pushByLegacyMethod(alertRepo, alert, pushAlert, m)
		}
	}
	return nil
}

func pushByConfigId(alertRepo repo.IAlertRepo, alert dto.AlertDTO, pushAlert dto.PushAlert, configId uint) {
	config, err := alertRepo.GetConfigById(configId)
	if err != nil {
		global.LOG.Errorf("alert config not found for id %d: %v", configId, err)
		return
	}
	sendAlert(alertRepo, alert, pushAlert, config)
}

func pushByLegacyMethod(alertRepo repo.IAlertRepo, alert dto.AlertDTO, pushAlert dto.PushAlert, method string) {
	if method == "mail" {
		method = constant.Email
	}
	config, err := alertRepo.GetConfig(alertRepo.WithByType(method))
	if err != nil {
		return
	}
	sendAlert(alertRepo, alert, pushAlert, config)
}

func DeliverConfiguredTaskAlert(configs []model.AlertConfig, alert dto.AlertDTO, push dto.PushAlert) {
	if len(configs) == 0 || !alertUtil.CheckSendTimeRange(alertUtil.GetCronJobType(alert.Type)) {
		return
	}
	alertRepo := repo.NewIAlertRepo()
	for _, config := range configs {
		sendAlertWithQuota(alertRepo, alert, push, config, alert.Project)
	}
}

func sendAlert(alertRepo repo.IAlertRepo, alert dto.AlertDTO, pushAlert dto.PushAlert, config model.AlertConfig) {
	sendAlertWithQuota(alertRepo, alert, pushAlert, config, strconv.Itoa(int(pushAlert.EntryID)))
}

func sendAlertWithQuota(alertRepo repo.IAlertRepo, alert dto.AlertDTO, pushAlert dto.PushAlert, config model.AlertConfig, quota string) {
	if !alertUtil.IsAlertConfigEnabled(config) {
		return
	}
	methodStr := strconv.Itoa(int(config.ID))
	switch config.Type {
	case constant.SMS:
		if !alertUtil.CheckSMSSendLimit(config, methodStr) {
			return
		}
	case constant.Email, constant.Bark, constant.WeCom, constant.DingTalk, constant.FeiShu, constant.Custom:
	default:
		return
	}
	alertType := alertUtil.GetCronJobType(alert.Type)
	todayCount, _, err := alertRepo.LoadTaskCount(alertType, quota, methodStr)
	if err != nil || alert.SendCount <= todayCount {
		return
	}
	create := dto.AlertLogCreate{
		Type:    alertType,
		AlertId: alert.ID,
		Count:   todayCount + 1,
		Method:  methodStr,
	}

	queued := false
	channel := config.Type
	if config.Type == constant.SMS {
		err = xpack.AlertProvider.CreateTaskScanSMSAlertLog(alert, alert.Type, create, pushAlert, config, methodStr)
	} else {
		transport := xpack.MultiNodeProvider.LoadRequestTransport()
		agentInfo, _ := xpack.MultiNodeProvider.GetAgentInfo()
		switch config.Type {
		case constant.Email:
			err = alertUtil.CreateTaskScanEmailAlertLog(alert, create, pushAlert, constant.Email, transport, agentInfo, config)
		case constant.Bark:
			params := alertUtil.CreateTaskAlertParams(pushAlert)
			create.AlertDetail = alertUtil.ProcessAlertDetail(alert, pushAlert.TaskName, params, constant.Bark)
			create.AlertRule = alertUtil.ProcessAlertRule(alert)
			err = alertUtil.CreateBarkAlertLog(create, alert, params, transport, agentInfo, config)
		default:
			channel = methodStr + " webhook"
			if config.Type == constant.Custom {
				task := dto.AlertTaskMetadata{
					AlertID:   alert.ID,
					Type:      alertType,
					Quota:     quota,
					QuotaType: quota,
					Method:    methodStr,
				}
				result, deliveryErr := xpack.DeliverTaskScanCustomWebhookAlertLog(alert, alert.Type, create, pushAlert, config, transport, agentInfo, task)
				queued, err = result.Queued, deliveryErr
				if err == nil && queued {
					_, err = alertUtil.RecordQueuedAlertTask(result.LogID, task)
				}
			} else {
				err = xpack.AlertProvider.CreateTaskScanWebhookAlertLog(alert, alert.Type, create, pushAlert, config, transport, agentInfo)
			}
		}
	}
	if err != nil {
		global.LOG.Errorf("%s alert %s push failed: %v", alert.Type, channel, err)
		return
	}
	if !queued {
		alertUtil.CreateNewAlertTask(quota, alertType, quota, methodStr)
	}
}
