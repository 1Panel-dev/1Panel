package migrations

import (
	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/go-gormigrate/gormigrate/v2"
	"gorm.io/gorm"
)

var AddBackupCompression = &gormigrate.Migration{
	ID: "20261211-backup-compression",
	Migrate: func(db *gorm.DB) error {
		if !db.Migrator().HasColumn(&model.Cronjob{}, "CompressType") {
			return db.Migrator().AddColumn(&model.Cronjob{}, "CompressType")
		}
		return nil
	},
}
