package migrations

import (
	"encoding/json"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/encrypt"
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

var RegisterPgvectorDatabases = &gormigrate.Migration{
	ID: "20261210-register-pgvector-databases",
	Migrate: func(db *gorm.DB) error {
		return db.Transaction(func(tx *gorm.DB) error {
			var installs []model.AppInstall
			if err := tx.Table("app_installs").
				Select("app_installs.*").
				Joins("JOIN apps ON apps.id = app_installs.app_id").
				Where("apps.key = ? AND app_installs.status <> ?", constant.AppPgvector, constant.StatusDeleted).
				Where("NOT EXISTS (SELECT 1 FROM databases WHERE databases.app_install_id = app_installs.id OR databases.name = app_installs.name)").
				Order("app_installs.id").
				Find(&installs).Error; err != nil {
				return err
			}
			for _, install := range installs {
				var env map[string]interface{}
				if err := json.Unmarshal([]byte(install.Env), &env); err != nil {
					return err
				}
				username, _ := env["PANEL_DB_ROOT_USER"].(string)
				password, _ := env["PANEL_DB_ROOT_PASSWORD"].(string)
				encrypted, err := encrypt.StringEncrypt(password)
				if err != nil {
					return err
				}
				paramMap := make(map[string]interface{})
				if install.Param != "" {
					if err := json.Unmarshal([]byte(install.Param), &paramMap); err != nil {
						return err
					}
				}
				if paramMap == nil {
					paramMap = make(map[string]interface{})
				}
				paramMap["PANEL_DB_ROOT_USER"] = username
				paramMap["PANEL_DB_ROOT_PASSWORD"] = password
				params, err := json.Marshal(paramMap)
				if err != nil {
					return err
				}
				if err := tx.Model(&model.AppInstall{}).Where("id = ?", install.ID).Update("param", string(params)).Error; err != nil {
					return err
				}
				database := model.Database{
					AppInstallID: install.ID,
					Name:         install.Name,
					Type:         constant.AppPgvector,
					Version:      install.Version,
					From:         "local",
					Address:      install.ServiceName,
					Port:         5432,
					Username:     username,
					Password:     encrypted,
				}
				if err := tx.Create(&database).Error; err != nil {
					return err
				}
			}
			return nil
		})
	},
}
