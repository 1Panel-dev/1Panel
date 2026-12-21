package service

import (
	"bufio"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/1Panel-dev/1Panel/agent/app/dto"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/utils/compose"
)

type DBCommonService struct{}

type IDBCommonService interface {
	LoadBaseInfo(req dto.OperationWithNameAndType) (*dto.DBBaseInfo, error)
	LoadDatabaseFile(req dto.OperationWithNameAndType) (string, error)

	UpdateConfByFile(req dto.DBConfUpdateByFile) error
}

func NewIDBCommonService() IDBCommonService {
	return &DBCommonService{}
}

func (u *DBCommonService) LoadBaseInfo(req dto.OperationWithNameAndType) (*dto.DBBaseInfo, error) {
	var data dto.DBBaseInfo
	app, err := appInstallRepo.LoadBaseInfo(req.Type, req.Name)
	if err != nil {
		return nil, err
	}
	data.ContainerName = app.ContainerName
	data.Name = app.Name
	data.Port = app.Port

	return &data, nil
}

func (u *DBCommonService) LoadDatabaseFile(req dto.OperationWithNameAndType) (string, error) {
	filePath := ""
	safeName := filepath.Base(req.Name)
	if safeName != req.Name || strings.Contains(safeName, "..") {
		return "", buserr.New("ErrInvalidParams")
	}
	switch req.Type {
	case "mysql-cluster-conf":
		filePath = path.Join(global.Dir.DataDir, fmt.Sprintf("apps/mysql-cluster/%s/conf/my.cnf", req.Name))
	case "postgresql-cluster-conf":
		filePath = path.Join(global.Dir.DataDir, fmt.Sprintf("apps/postgresql-cluster/%s/data/postgresql.conf", req.Name))
	case "mysql-conf":
		filePath = path.Join(global.Dir.DataDir, fmt.Sprintf("apps/mysql/%s/conf/my.cnf", req.Name))
	case "mariadb-conf":
		filePath = path.Join(global.Dir.DataDir, fmt.Sprintf("apps/mariadb/%s/conf/my.cnf", req.Name))
	case "postgresql-conf", "pgvector-conf":
		database, err := databaseRepo.Get(repo.WithByName(req.Name))
		if err != nil {
			return "", err
		}
		filePath = path.Join(global.Dir.DataDir, fmt.Sprintf("apps/%s/%s/data/postgresql.conf", strings.TrimSuffix(req.Type, "-conf"), req.Name))
		if majorVersion, err := postgresqlMajorVersion(database.Type, database.Version); err == nil && majorVersion >= 18 {
			filePath = path.Join(global.Dir.DataDir, fmt.Sprintf("apps/%s/%s/data/%d/docker/postgresql.conf", strings.TrimSuffix(req.Type, "-conf"), req.Name, majorVersion))
		}
	case "redis-conf":
		filePath = path.Join(global.Dir.DataDir, fmt.Sprintf("apps/redis/%s/conf/redis.conf", req.Name))
	case "redis-cluster-conf":
		filePath = path.Join(global.Dir.DataDir, fmt.Sprintf("apps/redis-cluster/%s/conf/redis.conf", req.Name))
	}
	if _, err := os.Stat(filePath); err != nil {
		return "", buserr.New("ErrHttpReqNotFound")
	}
	content, err := os.ReadFile(filePath)
	if err != nil {
		return "", err
	}
	return string(content), nil
}

func (u *DBCommonService) UpdateConfByFile(req dto.DBConfUpdateByFile) error {
	app, err := appInstallRepo.LoadBaseInfo(req.Type, req.Database)
	if err != nil {
		return err
	}
	path := ""
	switch req.Type {
	case constant.AppMariaDB, constant.AppMysql, constant.AppMysqlCluster:
		path = fmt.Sprintf("%s/%s/%s/conf/my.cnf", global.Dir.AppInstallDir, req.Type, app.Name)
	case constant.AppPostgresqlCluster:
		path = fmt.Sprintf("%s/%s/%s/data/postgresql.conf", global.Dir.AppInstallDir, req.Type, app.Name)
	case constant.AppPostgresql, constant.AppPgvector:
		path = fmt.Sprintf("%s/%s/%s/data/postgresql.conf", global.Dir.AppInstallDir, req.Type, app.Name)
		if majorVersion, err := postgresqlMajorVersion(req.Type, app.Version); err == nil && majorVersion >= 18 {
			path = fmt.Sprintf("%s/%s/%s/data/%d/docker/postgresql.conf", global.Dir.AppInstallDir, req.Type, app.Name, majorVersion)
		}
	case constant.AppRedis, constant.AppRedisCluster:
		path = fmt.Sprintf("%s/%s/%s/conf/redis.conf", global.Dir.AppInstallDir, req.Type, app.Name)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0640)
	if err != nil {
		return err
	}
	defer file.Close()
	write := bufio.NewWriter(file)
	_, _ = write.WriteString(req.File)
	write.Flush()
	if _, err := compose.Restart(fmt.Sprintf("%s/%s/%s/docker-compose.yml", global.Dir.AppInstallDir, req.Type, app.Name)); err != nil {
		return err
	}
	return nil
}

func postgresqlMajorVersion(appType, version string) (int, error) {
	if appType == constant.AppPgvector {
		_, pgVersion, ok := strings.Cut(version, "-pg")
		if !ok {
			return 0, fmt.Errorf("invalid pgvector version %q", version)
		}
		version = pgVersion
	}
	return strconv.Atoi(strings.SplitN(version, ".", 2)[0])
}
