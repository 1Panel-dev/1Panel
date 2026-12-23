package utils

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	alertutil "github.com/1Panel-dev/1Panel/agent/utils/alert"
	"gorm.io/gorm"
)

const DefaultCommonAlertConfig = `{"isOffline":"Disable","alertSendTimeRange":{"noticeAlert":{"sendTimeRange":"08:00:00 - 23:59:59","type":["ssl","siteEndTime","panelPwdEndTime","panelUpdate","appUpdate"]},"resourceAlert":{"sendTimeRange":"00:00:00 - 23:59:59","type":["clams","cronJob","cpu","memory","load","disk"]}}}`

// Keep additional fields and numeric values when migrating older configurations.
func DecodeAlertConfig(raw string) (map[string]any, error) {
	var config map[string]any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&config); err != nil {
		return nil, err
	}
	if config == nil || !json.Valid([]byte(raw)) {
		return nil, errors.New("invalid alert config")
	}
	return config, nil
}

func MigrateAppUpdateAlertTimeRange(tx *gorm.DB) error {
	return MigrateAlertTimeRange(tx, "noticeAlert", alertutil.AppUpdateAlertType)
}

// MigrateAlertTimeRange adds missing types without moving any user-selected types.
func MigrateAlertTimeRange(tx *gorm.DB, group string, names ...string) error {
	var configs []model.AlertConfig
	if err := tx.Select("id", "config").Where("type = ?", constant.CommonConfig).Find(&configs).Error; err != nil {
		return err
	}
	for _, config := range configs {
		common, err := DecodeAlertConfig(config.Config)
		if err != nil || !addMissingAlertTypes(common, group, names) {
			continue
		}
		data, err := json.Marshal(common)
		if err != nil {
			return err
		}
		if err := tx.Model(&config).UpdateColumn("config", string(data)).Error; err != nil {
			return err
		}
	}
	return nil
}

func addMissingAlertTypes(common map[string]any, group string, names []string) bool {
	ranges, _ := common["alertSendTimeRange"].(map[string]any)
	target, _ := ranges[group].(map[string]any)
	if target == nil {
		return false
	}
	assigned := make(map[string]bool)
	for _, key := range []string{"noticeAlert", "resourceAlert"} {
		category, _ := ranges[key].(map[string]any)
		types, ok := category["type"].([]any)
		if !ok && category["type"] != nil {
			return false
		}
		for _, item := range types {
			if name, ok := item.(string); ok {
				assigned[name] = true
			}
		}
	}
	types, _ := target["type"].([]any)
	originalLen := len(types)
	for _, name := range names {
		if !assigned[name] {
			types = append(types, name)
			assigned[name] = true
		}
	}
	if len(types) == originalLen {
		return false
	}
	target["type"] = types
	return true
}
