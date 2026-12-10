package service

import (
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/constant"
)

func (a AlertService) EnabledTaskAlertChannels() ([]model.AlertConfig, error) {
	configs, err := alertRepo.AlertConfigList(repo.WithByStatus(constant.AlertEnable))
	if err != nil {
		return nil, err
	}
	available := make([]model.AlertConfig, 0, len(configs))
	for _, config := range configs {
		if _, ok := supportedAlertMethodTypes[config.Type]; !ok {
			continue
		}
		if a.validateAlertMethodEntitlement([]string{config.Type}) == nil {
			available = append(available, config)
		}
	}
	return available, nil
}

func TaskAlertChannelDisplayName(config model.AlertConfig) string {
	return alertConfigDisplayName(config.Type, config.Config)
}
