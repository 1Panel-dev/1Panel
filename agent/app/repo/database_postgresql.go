package repo

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/encrypt"
	"gorm.io/gorm"
)

type PostgresqlRepo struct{}

type IPostgresqlRepo interface {
	Get(opts ...DBOption) (model.DatabasePostgresql, error)
	WithByPostgresqlName(postgresqlName string) DBOption
	List(opts ...DBOption) ([]model.DatabasePostgresql, error)
	Page(limit, offset int, opts ...DBOption) (int64, []model.DatabasePostgresql, error)
	Create(ctx context.Context, postgresql *model.DatabasePostgresql) error
	Delete(ctx context.Context, opts ...DBOption) error
	Update(id uint, vars map[string]interface{}) error
	SaveUserPassword(user *model.DatabaseUser) error
	DeleteLocal(ctx context.Context) error
}

func NewIPostgresqlRepo() IPostgresqlRepo {
	return &PostgresqlRepo{}
}

func (u *PostgresqlRepo) Get(opts ...DBOption) (model.DatabasePostgresql, error) {
	var postgresql model.DatabasePostgresql
	db := global.DB
	for _, opt := range opts {
		db = opt(db)
	}
	if err := db.First(&postgresql).Error; err != nil {
		return postgresql, err
	}

	pass, err := encrypt.StringDecrypt(postgresql.Password)
	if err != nil {
		global.LOG.Errorf("decrypt database db %s password failed, err: %v", postgresql.Name, err)
	}
	postgresql.Password = pass
	return postgresql, err
}

func (u *PostgresqlRepo) List(opts ...DBOption) ([]model.DatabasePostgresql, error) {
	var postgresqls []model.DatabasePostgresql
	db := global.DB.Model(&model.DatabasePostgresql{})
	for _, opt := range opts {
		db = opt(db)
	}
	if err := db.Find(&postgresqls).Error; err != nil {
		return postgresqls, err
	}
	for i := 0; i < len(postgresqls); i++ {
		pass, err := encrypt.StringDecrypt(postgresqls[i].Password)
		if err != nil {
			global.LOG.Errorf("decrypt database db %s password failed, err: %v", postgresqls[i].Name, err)
		}
		postgresqls[i].Password = pass
	}
	return postgresqls, nil
}

func (u *PostgresqlRepo) Page(page, size int, opts ...DBOption) (int64, []model.DatabasePostgresql, error) {
	var postgresqls []model.DatabasePostgresql
	db := global.DB.Model(&model.DatabasePostgresql{})
	for _, opt := range opts {
		db = opt(db)
	}
	count := int64(0)
	db = db.Count(&count)
	if err := db.Limit(size).Offset(size * (page - 1)).Find(&postgresqls).Error; err != nil {
		return count, postgresqls, err
	}
	for i := 0; i < len(postgresqls); i++ {
		pass, err := encrypt.StringDecrypt(postgresqls[i].Password)
		if err != nil {
			global.LOG.Errorf("decrypt database db %s password failed, err: %v", postgresqls[i].Name, err)
		}
		postgresqls[i].Password = pass
	}
	return count, postgresqls, nil
}

func (u *PostgresqlRepo) Create(ctx context.Context, postgresql *model.DatabasePostgresql) error {
	pass, err := encrypt.StringEncrypt(postgresql.Password)
	if err != nil {
		return fmt.Errorf("decrypt database db %s password failed, err: %v", postgresql.Name, err)
	}
	postgresql.Password = pass
	return getTx(ctx).Create(postgresql).Error
}

func (u *PostgresqlRepo) Delete(ctx context.Context, opts ...DBOption) error {
	return getTx(ctx, opts...).Delete(&model.DatabasePostgresql{}).Error
}

func (u *PostgresqlRepo) DeleteLocal(ctx context.Context) error {
	return getTx(ctx).Where("`from` = ?", "local").Delete(&model.DatabasePostgresql{}).Error
}

func (u *PostgresqlRepo) Update(id uint, vars map[string]interface{}) error {
	return global.DB.Model(&model.DatabasePostgresql{}).Where("id = ?", id).Updates(vars).Error
}

func (u *PostgresqlRepo) SaveUserPassword(user *model.DatabaseUser) error {
	password, err := encrypt.StringEncrypt(user.Password)
	if err != nil {
		return err
	}
	user.Password = password
	return global.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(user).Error; err != nil {
			return err
		}
		return tx.Model(&model.DatabasePostgresql{}).Where("postgresql_name = ? AND username = ?", user.Database, user.Username).Update("password", password).Error
	})
}

func (u *PostgresqlRepo) WithByPostgresqlName(postgresqlName string) DBOption {
	return func(g *gorm.DB) *gorm.DB {
		return g.Where("postgresql_name = ?", postgresqlName)
	}
}

// DeleteInstalledPostgresqlRecords only cleans up metadata owned by this local install.
func DeleteInstalledPostgresqlRecords(ctx context.Context, install model.AppInstall) error {
	tx := getTx(ctx)
	var count int64
	if err := tx.Model(&model.Database{}).Where("app_install_id = ? AND name = ? AND type = ? AND `from` = ?", install.ID, install.Name, install.App.Key, constant.AppResourceLocal).Count(&count).Error; err != nil || count == 0 {
		return err
	}
	if err := tx.Where("type = ? AND `database` = ?", constant.AppPostgresql, install.Name).Delete(&model.DatabaseUser{}).Error; err != nil {
		return err
	}
	return tx.Where("postgresql_name = ? AND `from` = ?", install.Name, constant.AppResourceLocal).Delete(&model.DatabasePostgresql{}).Error
}

// RegisterPgvectorDatabases registers legacy installs; app synchronization retries skipped records.
func RegisterPgvectorDatabases(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var installs []struct {
			model.AppInstall
			NameConflict bool
		}
		if err := tx.Table("app_installs").
			Select("app_installs.*, EXISTS (SELECT 1 FROM databases WHERE databases.name = app_installs.name) AS name_conflict").
			Joins("JOIN apps ON apps.id = app_installs.app_id").
			Where("apps.key = ? AND app_installs.status NOT IN ?", constant.AppPgvector, []string{constant.StatusDeleted, constant.StatusInstalling, constant.StatusInstallErr}).
			Where("NOT EXISTS (SELECT 1 FROM databases WHERE databases.app_install_id = app_installs.id)").
			Order("app_installs.id").
			Find(&installs).Error; err != nil {
			return err
		}
		for _, install := range installs {
			if install.NameConflict {
				if global.LOG != nil {
					global.LOG.Warnf("pgvector install %d (%s): database name already exists; resolve the conflict and synchronize installed apps to retry", install.ID, install.Name)
				}
				continue
			}
			var env map[string]interface{}
			if err := json.Unmarshal([]byte(install.Env), &env); err != nil {
				if global.LOG != nil {
					global.LOG.Warnf("pgvector install %d: invalid environment; repair metadata and synchronize installed apps to retry", install.ID)
				}
				continue
			}
			username, _ := env["PANEL_DB_ROOT_USER"].(string)
			password, _ := env["PANEL_DB_ROOT_PASSWORD"].(string)
			if username == "" || password == "" {
				if global.LOG != nil {
					global.LOG.Warnf("pgvector install %d: missing database credentials; repair metadata and synchronize installed apps to retry", install.ID)
				}
				continue
			}
			paramMap := make(map[string]interface{})
			if install.Param != "" {
				if err := json.Unmarshal([]byte(install.Param), &paramMap); err != nil {
					if global.LOG != nil {
						global.LOG.Warnf("pgvector install %d: invalid parameters; repair metadata and synchronize installed apps to retry", install.ID)
					}
					continue
				}
			}
			encrypted, err := encrypt.StringEncrypt(password)
			if err != nil {
				return err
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
}
