package migrations

import (
	"github.com/1Panel-dev/1Panel/core/app/model"
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

var AddPanelMCP = &gormigrate.Migration{
	ID: "20261009-panel-mcp",
	Migrate: func(tx *gorm.DB) error {
		if err := tx.Migrator().DropTable(&model.MCPSetting{}); err != nil {
			return err
		}
		return tx.AutoMigrate(&model.MCPCredential{}, &model.MCPGrant{}, &model.MCPInvocation{}, &model.MCPSetting{})
	},
}

var AddPanelMCPAppVersion = &gormigrate.Migration{
	ID: "20261211-panel-mcp-app-version",
	Migrate: func(tx *gorm.DB) error {
		if tx.Migrator().HasColumn(&model.MCPSetting{}, "AppVersion") {
			return nil
		}
		return tx.Migrator().AddColumn(&model.MCPSetting{}, "AppVersion")
	},
}
