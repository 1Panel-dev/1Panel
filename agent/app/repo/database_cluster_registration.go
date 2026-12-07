package repo

import (
	"context"
	"errors"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"gorm.io/gorm"
)

var (
	ErrInvalidClusterRegistration = errors.New("invalid cluster registration identity")
	ErrClusterRegistrationInUse   = errors.New("cluster registration belongs to an existing installation")
	ErrClusterRegistrationChanged = errors.New("cluster registration ownership changed")
)

func (d *DatabaseRepo) DeleteMissingClusterRegistration(ctx context.Context, appInstallID uint, appKey, name string) error {
	if appInstallID == 0 || !constant.IsClusterApp(appKey) || strings.TrimSpace(name) == "" {
		return ErrInvalidClusterRegistration
	}
	return getTx(ctx).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var install model.AppInstall
		err := tx.Select("id").Where("id = ? OR name = ?", appInstallID, name).Take(&install).Error
		if err == nil {
			return ErrClusterRegistrationInUse
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}

		var registration model.Database
		err = WithByName(name)(tx).Select("id", "app_install_id", "type", "from").Take(&registration).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if registration.AppInstallID != appInstallID || registration.Type != appKey || registration.From != "local" {
			return ErrClusterRegistrationChanged
		}

		txCtx := context.WithValue(ctx, constant.DB, tx)
		switch appKey {
		case constant.AppMysqlCluster:
			mysql := NewIMysqlRepo()
			if err := mysql.Delete(txCtx, mysql.WithByMysqlName(name), WithByFrom("local")); err != nil {
				return err
			}
		case constant.AppPostgresqlCluster:
			postgres := NewIPostgresqlRepo()
			if err := postgres.Delete(txCtx, postgres.WithByPostgresqlName(name), WithByFrom("local")); err != nil {
				return err
			}
		}
		return d.Delete(txCtx, WithByID(registration.ID), d.WithAppInstallID(appInstallID))
	})
}
