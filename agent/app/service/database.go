package service

import (
	"context"
	"fmt"
	"os"
	"path"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
	"github.com/1Panel-dev/1Panel/agent/utils/encrypt"
	"github.com/1Panel-dev/1Panel/agent/utils/mysql"
	"github.com/1Panel-dev/1Panel/agent/utils/mysql/client"
	"github.com/1Panel-dev/1Panel/agent/utils/postgresql"
	pgclient "github.com/1Panel-dev/1Panel/agent/utils/postgresql/client"
	redisclient "github.com/1Panel-dev/1Panel/agent/utils/redis"
	"github.com/jinzhu/copier"
	"github.com/pkg/errors"
)

type DatabaseService struct{}

type IDatabaseService interface {
	Get(name string) (dto.DatabaseInfo, error)
	SearchWithPage(search dto.DatabaseSearch) (int64, interface{}, error)
	CheckDatabase(req dto.DatabaseCreate) bool
	Create(req dto.DatabaseCreate) error
	Update(req dto.DatabaseUpdate) error
	DeleteCheck(id uint) ([]string, error)
	Delete(req dto.DatabaseDelete) error
	List(dbType string) ([]dto.DatabaseOption, error)
	LoadItems(dbType string) ([]dto.DatabaseItem, error)
}

func NewIDatabaseService() IDatabaseService {
	return &DatabaseService{}
}

func (u *DatabaseService) SearchWithPage(search dto.DatabaseSearch) (int64, interface{}, error) {
	total, dbs, err := databaseRepo.Page(search.Page, search.PageSize,
		databaseRepo.WithTypeList(search.Type),
		repo.WithByLikeNameOrDescription(search.Info),
		repo.WithOrderRuleBy(search.OrderBy, search.Order),
		databaseRepo.WithoutByFrom("local"),
	)
	var datas []dto.DatabaseInfo
	for _, db := range dbs {
		var item dto.DatabaseInfo
		if err := copier.Copy(&item, &db); err != nil {
			return 0, nil, buserr.WithDetail("ErrStructTransform", err.Error(), nil)
		}
		datas = append(datas, item)
	}
	return total, datas, err
}

func (u *DatabaseService) Get(name string) (dto.DatabaseInfo, error) {
	var data dto.DatabaseInfo
	remote, err := databaseRepo.Get(repo.WithByName(name))
	if err != nil {
		return data, err
	}
	if err := copier.Copy(&data, &remote); err != nil {
		return data, buserr.WithDetail("ErrStructTransform", err.Error(), nil)
	}
	return data, nil
}

func (u *DatabaseService) List(dbType string) ([]dto.DatabaseOption, error) {
	dbs, err := databaseRepo.GetList(databaseRepo.WithTypeList(dbType))
	if err != nil {
		return nil, err
	}
	var datas []dto.DatabaseOption
	for _, db := range dbs {
		var item dto.DatabaseOption
		if err := copier.Copy(&item, &db); err != nil {
			return nil, buserr.WithDetail("ErrStructTransform", err.Error(), nil)
		}
		item.Database = db.Name
		if db.From == "local" && constant.IsClusterApp(db.Type) {
			item.ClusterInstallID = db.AppInstallID
		}
		datas = append(datas, item)
	}
	return datas, err
}

// listDatabaseItems resolves one backup type without loading database passwords.
func listDatabaseItems(dbType string, ids []uint) ([]dto.DatabaseItem, error) {
	var table, instanceColumn string
	switch dbType {
	case constant.AppPostgresql, constant.AppPgvector, constant.AppPostgresqlCluster:
		table, instanceColumn = "database_postgresqls", "postgresql_name"
	case constant.AppMysql, constant.AppMariaDB, constant.AppMysqlCluster:
		table, instanceColumn = "database_mysqls", "mysql_name"
	case constant.AppMongodb:
		table, instanceColumn = "database_mongodbs", "mongodb_name"
	default:
		return nil, buserr.New("ErrInvalidParams")
	}
	query := global.DB.Table(table+" AS db").
		Select("db.id, db.name, instance.name AS database, db.`from`").
		Joins("JOIN databases AS instance ON instance.name = db."+instanceColumn).
		Where("instance.type = ? AND COALESCE(db.is_delete, false) = false", dbType)
	if ids != nil {
		query = query.Where("db.id IN ?", ids)
	}
	var items []dto.DatabaseItem
	err := query.Order("db.id").Scan(&items).Error
	return items, err
}

func (u *DatabaseService) LoadItems(dbType string) ([]dto.DatabaseItem, error) {
	var result []dto.DatabaseItem
	seen := make(map[string]bool)
	for _, kind := range strings.Split(dbType, ",") {
		if kind == "" || seen[kind] {
			continue
		}
		seen[kind] = true
		items, err := listDatabaseItems(kind, nil)
		if err != nil {
			return nil, err
		}
		result = append(result, items...)
	}
	return result, nil
}

func (u *DatabaseService) CheckDatabase(req dto.DatabaseCreate) bool {
	if (req.Type == constant.AppMysql || req.Type == constant.AppMariaDB || req.Type == constant.AppPostgresql || req.Type == constant.AppMongodb) && (cmd.CheckIllegal(req.Username, req.Password) || strings.Contains(req.Password, " ")) {
		return false
	}
	if req.Timeout == 0 {
		req.Timeout = 30
	}
	var err error
	switch req.Type {
	case constant.AppPostgresql:
		pgClient, connectErr := postgresql.NewPostgresqlClient(pgclient.DBInfo{
			From:      "remote",
			Address:   req.Address,
			Port:      req.Port,
			InitialDB: req.InitialDB,
			Username:  req.Username,
			Password:  req.Password,
			Timeout:   req.Timeout,
		})
		if connectErr == nil {
			pgClient.Close()
		}
		err = connectErr
	case constant.AppRedis:
		redisClient, connectErr := redisclient.NewRedisClient(redisclient.DBInfo{
			Address:  req.Address,
			Port:     req.Port,
			Password: req.Password,
			Timeout:  req.Timeout,
		})
		if connectErr == nil {
			_ = redisClient.Close()
		}
		err = connectErr
	case constant.AppMongodb:
		client, ctx, cancel, connectErr := newRemoteMongodbClient(mongodbConnectionInfoFromCreate(req))
		if connectErr == nil {
			defer cancel()
			defer client.Disconnect(ctx)
		}
		err = connectErr
	case "mysql", "mariadb":
		mysqlClient, connectErr := mysql.NewMysqlClient(client.DBInfo{
			From:     "remote",
			Address:  req.Address,
			Port:     req.Port,
			Username: req.Username,
			Password: req.Password,

			SSL:        req.SSL,
			RootCert:   req.RootCert,
			ClientKey:  req.ClientKey,
			ClientCert: req.ClientCert,
			SkipVerify: req.SkipVerify,
			Timeout:    req.Timeout,
		})
		if connectErr == nil {
			mysqlClient.Close()
		}
		err = connectErr
	}
	if err != nil {
		global.LOG.Errorf("check database connection failed, err: %v", err)
		return false
	}

	return true
}

func (u *DatabaseService) Create(req dto.DatabaseCreate) error {
	if (req.Type == constant.AppMysql || req.Type == constant.AppMariaDB || req.Type == constant.AppPostgresql || req.Type == constant.AppMongodb) && (cmd.CheckIllegal(req.Username, req.Password) || strings.Contains(req.Password, " ")) {
		return buserr.New("ErrCmdIllegal")
	}
	if req.Timeout == 0 {
		req.Timeout = 30
	}
	db, _ := databaseRepo.Get(repo.WithByName(req.Name))
	if db.ID != 0 {
		if db.From == "local" {
			return buserr.New("ErrLocalExist")
		}
		return buserr.New("ErrRecordExist")
	}
	switch req.Type {
	case constant.AppPostgresql:
		pgClient, err := postgresql.NewPostgresqlClient(pgclient.DBInfo{
			From:      "remote",
			Address:   req.Address,
			Port:      req.Port,
			InitialDB: req.InitialDB,
			Username:  req.Username,
			Password:  req.Password,
			Timeout:   req.Timeout,
		})
		if err != nil {
			return err
		}
		pgClient.Close()
	case constant.AppRedis:
		redisClient, err := redisclient.NewRedisClient(redisclient.DBInfo{
			Address:  req.Address,
			Port:     req.Port,
			Password: req.Password,
			Timeout:  req.Timeout,
		})
		if err != nil {
			return err
		}
		_ = redisClient.Close()
	case constant.AppMongodb:
		client, ctx, cancel, err := newRemoteMongodbClient(mongodbConnectionInfoFromCreate(req))
		if err != nil {
			return err
		}
		defer cancel()
		defer client.Disconnect(ctx)
	case "mysql", "mariadb":
		mysqlClient, err := mysql.NewMysqlClient(client.DBInfo{
			From:     "remote",
			Address:  req.Address,
			Port:     req.Port,
			Username: req.Username,
			Password: req.Password,

			SSL:        req.SSL,
			RootCert:   req.RootCert,
			ClientKey:  req.ClientKey,
			ClientCert: req.ClientCert,
			SkipVerify: req.SkipVerify,
			Timeout:    req.Timeout,
		})
		if err != nil {
			return err
		}
		mysqlClient.Close()
	default:
		return errors.New("database type not supported")
	}

	if err := copier.Copy(&db, &req); err != nil {
		return buserr.WithDetail("ErrStructTransform", err.Error(), nil)
	}
	if err := databaseRepo.Create(context.Background(), &db); err != nil {
		return err
	}
	return nil
}

func (u *DatabaseService) DeleteCheck(id uint) ([]string, error) {
	var appInUsed []string
	apps, _ := appInstallResourceRepo.GetBy(repo.WithByFrom("remote"), appInstallResourceRepo.WithLinkId(id))
	for _, app := range apps {
		appInstall, _ := appInstallRepo.GetFirst(repo.WithByID(app.AppInstallId))
		if appInstall.ID != 0 {
			appInUsed = append(appInUsed, appInstall.Name)
		}
	}

	return appInUsed, nil
}

func (u *DatabaseService) Delete(req dto.DatabaseDelete) error {
	db, _ := databaseRepo.Get(repo.WithByID(req.ID))
	if db.ID == 0 {
		return buserr.New("ErrRecordNotFound")
	}

	if req.DeleteBackup {
		uploadDir := path.Join(global.Dir.DataDir, fmt.Sprintf("uploads/database/%s/%s", db.Type, db.Name))
		if _, err := os.Stat(uploadDir); err == nil {
			_ = os.RemoveAll(uploadDir)
		}
		backupDir := path.Join(global.Dir.LocalBackupDir, fmt.Sprintf("database/%s/%s", db.Type, db.Name))
		if _, err := os.Stat(backupDir); err == nil {
			_ = os.RemoveAll(backupDir)
		}
		_ = backupRepo.DeleteRecord(context.Background(), repo.WithByType(db.Type), repo.WithByName(db.Name))
		global.LOG.Infof("delete database %s-%s backups successful", db.Type, db.Name)
	}

	if err := databaseRepo.Delete(context.Background(), repo.WithByID(req.ID)); err != nil && !req.ForceDelete {
		return err
	}
	if db.From != "local" {
		if db.Type == "mysql" || db.Type == "mariadb" {
			if err := mysqlRepo.Delete(context.Background(), mysqlRepo.WithByMysqlName(db.Name)); err != nil && !req.ForceDelete {
				return err
			}
		} else if db.Type == constant.AppMongodb {
			if err := mongodbRepo.Delete(context.Background(), mongodbRepo.WithByMongodbName(db.Name)); err != nil && !req.ForceDelete {
				return err
			}
		} else {
			if err := databaseUserRepo.Delete(repo.WithByType("postgresql"), databaseUserRepo.WithByDatabase(db.Name)); err != nil && !req.ForceDelete {
				return err
			}
			if err := postgresqlRepo.Delete(context.Background(), postgresqlRepo.WithByPostgresqlName(db.Name)); err != nil && !req.ForceDelete {
				return err
			}
		}
	}
	return nil
}

func (u *DatabaseService) Update(req dto.DatabaseUpdate) error {
	if (req.Type == constant.AppMysql || req.Type == constant.AppMariaDB || req.Type == constant.AppPostgresql || req.Type == constant.AppMongodb) && (cmd.CheckIllegal(req.Username, req.Password) || strings.Contains(req.Password, " ")) {
		return buserr.New("ErrCmdIllegal")
	}
	switch req.Type {
	case constant.AppPostgresql:
		pgClient, err := postgresql.NewPostgresqlClient(pgclient.DBInfo{
			From:      "remote",
			Address:   req.Address,
			Port:      req.Port,
			InitialDB: req.InitialDB,
			Username:  req.Username,
			Password:  req.Password,
			Timeout:   req.Timeout,
		})
		if err != nil {
			return err
		}
		pgClient.Close()
	case constant.AppRedis:
		redisClient, err := redisclient.NewRedisClient(redisclient.DBInfo{
			Address:  req.Address,
			Port:     req.Port,
			Password: req.Password,
			Timeout:  req.Timeout,
		})
		if err != nil {
			return err
		}
		_ = redisClient.Close()
	case constant.AppMongodb:
		client, ctx, cancel, err := newRemoteMongodbClient(mongodbConnectionInfoFromCreate(dto.DatabaseCreate{
			Address:    req.Address,
			Port:       req.Port,
			Username:   req.Username,
			Password:   req.Password,
			Timeout:    req.Timeout,
			SSL:        req.SSL,
			RootCert:   req.RootCert,
			ClientKey:  req.ClientKey,
			ClientCert: req.ClientCert,
			SkipVerify: req.SkipVerify,
		}))
		if err != nil {
			return err
		}
		defer cancel()
		defer client.Disconnect(ctx)
	case "mysql", "mariadb":
		mysqlClient, err := mysql.NewMysqlClient(client.DBInfo{
			From:     "remote",
			Address:  req.Address,
			Port:     req.Port,
			Username: req.Username,
			Password: req.Password,

			SSL:        req.SSL,
			RootCert:   req.RootCert,
			ClientKey:  req.ClientKey,
			ClientCert: req.ClientCert,
			SkipVerify: req.SkipVerify,
			Timeout:    req.Timeout,
		})
		if err != nil {
			return err
		}
		mysqlClient.Close()
	default:
		return errors.New("database type not supported")
	}

	pass, err := encrypt.StringEncrypt(req.Password)
	if err != nil {
		return fmt.Errorf("decrypt database password failed, err: %v", err)
	}

	upMap := make(map[string]interface{})
	upMap["type"] = req.Type
	upMap["version"] = req.Version
	upMap["address"] = req.Address
	upMap["port"] = req.Port
	upMap["username"] = req.Username
	upMap["password"] = pass
	upMap["initial_db"] = req.InitialDB
	upMap["timeout"] = req.Timeout
	upMap["description"] = req.Description
	upMap["ssl"] = req.SSL
	upMap["client_key"] = req.ClientKey
	upMap["client_cert"] = req.ClientCert
	upMap["root_cert"] = req.RootCert
	upMap["skip_verify"] = req.SkipVerify
	return databaseRepo.Update(req.ID, upMap)
}
