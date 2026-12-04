package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/1Panel-dev/1Panel/agent/utils/clusterarchive"
	"github.com/google/uuid"
)

const (
	clusterReplicationUser     = "REPLICATION_USER"
	clusterReplicationPassword = "REPLICATION_PASSWORD"
	clusterRestorePendingFile  = ".1panel-restore-credentials-pending"
)

var clusterReplicationUserPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

type ClusterRestoreCredentials struct {
	AdminPassword       string `json:"adminPassword,omitempty"`
	ReplicationUser     string `json:"replicationUser,omitempty"`
	ReplicationPassword string `json:"replicationPassword,omitempty"`
}

type clusterRestoreCredentialWork struct {
	ClusterRestoreCredentials
	engineVersion string
	retry         bool
}

func (c ClusterRestoreCredentials) empty() bool {
	return c.AdminPassword == "" && c.ReplicationUser == "" && c.ReplicationPassword == ""
}

func (c ClusterRestoreCredentials) validate(app string) error {
	if c.empty() {
		return nil
	}
	if app != constant.AppMysqlCluster && app != constant.AppPostgresqlCluster {
		return buserr.New("ErrClusterRestoreCredentialsInvalid")
	}
	if c.AdminPassword != "" && !validClusterPassword(c.AdminPassword) {
		return buserr.New("ErrClusterRestoreCredentialsInvalid")
	}
	if c.ReplicationUser != "" || c.ReplicationPassword != "" {
		maxLength := 32
		if app == constant.AppPostgresqlCluster {
			maxLength = 63
		}
		name := strings.ToLower(c.ReplicationUser)
		if !clusterReplicationUserPattern.MatchString(c.ReplicationUser) || len(name) > maxLength ||
			name == "root" || name == "postgres" || strings.HasPrefix(name, "pg_") ||
			strings.HasPrefix(name, "mysql_") || !validClusterPassword(c.ReplicationPassword) {
			return buserr.New("ErrClusterRestoreCredentialsInvalid")
		}
	}
	return nil
}

type clusterRestoreCredentialMarker struct {
	InstallID     uint   `json:"installID"`
	Template      string `json:"template"`
	EngineVersion string `json:"engineVersion"`
	Admin         bool   `json:"admin"`
	Replication   bool   `json:"replication"`
}

func loadClusterRestoreCredentialMarker(install model.AppInstall) (clusterRestoreCredentialMarker, error) {
	var marker clusterRestoreCredentialMarker
	path := filepath.Join(install.GetPath(), clusterRestorePendingFile)
	info, err := os.Lstat(path)
	if err != nil {
		return marker, err
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return marker, buserr.New("ErrClusterRestoreCredentialsNotPending")
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &marker) != nil || marker.InstallID != install.ID ||
		marker.Template != install.Version || marker.EngineVersion == "" || (!marker.Admin && !marker.Replication) {
		return marker, buserr.New("ErrClusterRestoreCredentialsNotPending")
	}
	return marker, nil
}

func finishClusterRestoreCredentials(ctx context.Context, install model.AppInstall, manifest clusterarchive.Manifest, credentials ClusterRestoreCredentials) error {
	marker := clusterRestoreCredentialMarker{
		InstallID: install.ID, Template: manifest.Template, EngineVersion: manifest.EngineVersion,
		Admin: credentials.AdminPassword != "", Replication: credentials.ReplicationUser != "",
	}
	data, err := json.Marshal(marker)
	if err != nil {
		return err
	}
	if err := writeUpgradeFile(filepath.Join(install.GetPath(), clusterRestorePendingFile), data, 0600); err != nil {
		return buserr.New("ErrClusterPasswordSave")
	}
	// The install task may change the in-memory Param without persisting it.
	// Use the stored snapshot as the baseline for the credential update.
	current, err := appInstallRepo.GetSnapshot(ctx, install.ID)
	if err != nil || current.App.Key != install.App.Key || current.Version != install.Version || current.ContainerName != install.ContainerName {
		return errors.Join(buserr.New("ErrClusterRestoreCredentialsPending"), buserr.New("ErrClusterPasswordSave"))
	}
	if err := completeClusterRestoreCredentials(ctx, current, marker, credentials, false); err != nil {
		return errors.Join(buserr.New("ErrClusterRestoreCredentialsPending"), err)
	}
	return nil
}

func StartClusterRestoreCredentialsRetry(ctx context.Context, id uint, taskID string, credentials ClusterRestoreCredentials) error {
	uid, err := uuid.Parse(taskID)
	if err != nil || uid == uuid.Nil || uid.String() != taskID {
		return buserr.New("ErrClusterRestoreCredentialsInvalid")
	}
	unlock, err := lockClusterDataOperation(model.AppInstall{BaseModel: model.BaseModel{ID: id}})
	if err != nil {
		return err
	}
	started := false
	defer func() {
		if !started {
			unlock()
		}
	}()
	install, err := appInstallRepo.GetSnapshot(ctx, id)
	if err != nil || install.ID == 0 || !strings.HasSuffix(install.Version, "-master") {
		return buserr.New("ErrClusterRestoreCredentialsNotPending")
	}
	if _, err := validateClusterRestoreCredentialsRetry(install, credentials); err != nil {
		return err
	}
	retry, err := task.NewTaskWithOps(install.Name, task.TaskUpdate, task.TaskScopeApp, taskID, install.ID)
	if err != nil {
		return err
	}
	retry.AddSubTaskWithAliasAndOps("TaskClusterRestoreCredentials", func(t *task.Task) error {
		ctx, cancel := context.WithTimeout(t.TaskCtx, 5*time.Minute)
		defer cancel()
		current, err := appInstallRepo.GetSnapshot(ctx, id)
		if err != nil || current.ID != install.ID || current.App.Key != install.App.Key || current.Version != install.Version {
			return buserr.New("ErrClusterRestoreCredentialsNotPending")
		}
		marker, err := validateClusterRestoreCredentialsRetry(current, credentials)
		if err != nil {
			return err
		}
		return completeClusterRestoreCredentials(ctx, current, marker, credentials, true)
	}, nil, 0, 0)
	if err := retry.ExecuteAsync(func(error) { unlock() }); err != nil {
		return err
	}
	started = true
	return nil
}

func validateClusterRestoreCredentialsRetry(install model.AppInstall, credentials ClusterRestoreCredentials) (clusterRestoreCredentialMarker, error) {
	marker, err := loadClusterRestoreCredentialMarker(install)
	if err != nil {
		return marker, buserr.New("ErrClusterRestoreCredentialsNotPending")
	}
	if marker.Admin != (credentials.AdminPassword != "") || marker.Replication != (credentials.ReplicationUser != "") {
		return marker, buserr.New("ErrClusterRestoreCredentialsInvalid")
	}
	return marker, credentials.validate(install.App.Key)
}

func completeClusterRestoreCredentials(ctx context.Context, install model.AppInstall, marker clusterRestoreCredentialMarker, credentials ClusterRestoreCredentials, retry bool) error {
	if err := guardClusterRestore(install); err != nil {
		return err
	}
	db, err := newClusterDatabase(install)
	if err != nil {
		return buserr.New("ErrClusterPasswordConfiguration")
	}
	password := credentials.AdminPassword
	if password == "" {
		password = db.env[clusterSQLPassword]
	}
	req := ClusterPasswordMemberRequest{
		InstallID: install.ID, App: install.App.Key, Template: install.Version,
		Role: "master", Action: "rotate", NewPassword: password,
	}
	if !validClusterPasswordRequest(req) {
		return buserr.New("ErrClusterRestoreCredentialsInvalid")
	}
	work := clusterRestoreCredentialWork{ClusterRestoreCredentials: credentials, engineVersion: marker.EngineVersion, retry: retry}
	if _, err := applyClusterMemberPassword(ctx, install, req, &work); err != nil {
		return err
	}
	if retry {
		install.Status, install.Message = constant.StatusRunning, ""
		if err := appInstallRepo.UpdateStatus(&install, false); err != nil {
			return buserr.New("ErrClusterPasswordSave")
		}
	}
	return os.Remove(filepath.Join(install.GetPath(), clusterRestorePendingFile))
}

func verifyClusterRestoreCredentialVersion(ctx context.Context, db clusterDatabase, password, expected string) error {
	var version string
	var err error
	if db.install.App.Key == constant.AppMysqlCluster {
		version, err = mysqlClusterPasswordQuery(ctx, db, password, "SELECT VERSION()")
	} else {
		version, err = postgresClusterPasswordQuery(ctx, db, password, "SHOW server_version")
	}
	if err != nil || version != expected {
		return buserr.WithMap("ErrClusterRestoreEngineVersion", map[string]interface{}{"current": version, "expected": expected}, nil)
	}
	return nil
}

func waitForRetryRestoreCredentials(ctx context.Context, db clusterDatabase, req ClusterPasswordMemberRequest, saved string) (string, ClusterPasswordMemberResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		password, result, err := loadClusterPasswordMember(ctx, db, req, saved)
		if err == nil {
			return password, result, nil
		}
		select {
		case <-ctx.Done():
			return password, result, err
		case <-ticker.C:
		}
	}
}

func applyClusterRestoreReplication(ctx context.Context, db clusterDatabase, admin string, credentials ClusterRestoreCredentials) error {
	if db.install.App.Key == constant.AppMysqlCluster {
		if err := applyMySQLRestoreReplication(ctx, db, admin, credentials); err != nil {
			return err
		}
	} else {
		if err := applyPostgresRestoreReplication(ctx, db, admin, credentials); err != nil {
			return err
		}
	}
	return verifyClusterRestoreReplication(ctx, db, credentials)
}

func applyMySQLRestoreReplication(ctx context.Context, db clusterDatabase, admin string, credentials ClusterRestoreCredentials) error {
	unavailable := buserr.New("ErrClusterRestoreReplicationCredentials")
	user := credentials.ReplicationUser
	accounts, err := mysqlClusterPasswordQuery(ctx, db, admin,
		"SELECT CONCAT(Host, ',', Repl_slave_priv, ',', Super_priv) FROM mysql.user WHERE User = '"+user+"'")
	if err != nil {
		return unavailable
	}
	account := "'" + user + "'@'%'"
	password := "'" + strings.ReplaceAll(credentials.ReplicationPassword, "'", "''") + "'"
	query := "SET SESSION sql_mode = 'NO_BACKSLASH_ESCAPES';\n"
	switch accounts {
	case "":
		query += "CREATE USER " + account + " IDENTIFIED BY " + password + ";\n"
	case "%,Y,N":
		grants, err := mysqlClusterPasswordQuery(ctx, db, admin, "SHOW GRANTS FOR "+account)
		if err != nil || !mysqlDedicatedRestoreReplicationGrants(grants) {
			return unavailable
		}
		query += "ALTER USER " + account + " IDENTIFIED BY " + password + ";\n"
	case "%,N,N":
		// CREATE USER may have succeeded before the replication grant did. Require proof of control.
		grants, err := mysqlRestoreReplicationGrants(ctx, db, user, credentials.ReplicationPassword)
		if err != nil || !strings.HasPrefix(grants, "GRANT USAGE ON *.* TO ") || strings.Contains(grants, "\n") {
			return unavailable
		}
	default:
		return unavailable
	}
	query += "GRANT REPLICATION SLAVE ON *.* TO " + account + ";\n"
	if err := db.exec(ctx, io.Discard, strings.NewReader(query), "MYSQL_PWD", admin,
		"mysql", "--host=127.0.0.1", "--user=root", "--batch", "--binary-mode", "--default-character-set=utf8mb4"); err != nil {
		return unavailable
	}
	return nil
}

func mysqlDedicatedRestoreReplicationGrants(grants string) bool {
	replication := false
	for _, line := range strings.Split(grants, "\n") {
		privileges, _, ok := strings.Cut(strings.TrimPrefix(line, "GRANT "), " ON *.* TO ")
		if !strings.HasPrefix(line, "GRANT ") || !ok || strings.Contains(line, " WITH GRANT OPTION") {
			return false
		}
		for _, privilege := range strings.Split(privileges, ", ") {
			switch privilege {
			case "REPLICATION SLAVE":
				replication = true
			case "USAGE", "REPLICATION CLIENT":
			default:
				return false
			}
		}
	}
	return replication
}

func applyPostgresRestoreReplication(ctx context.Context, db clusterDatabase, admin string, credentials ClusterRestoreCredentials) error {
	unavailable := buserr.New("ErrClusterRestoreReplicationCredentials")
	user := credentials.ReplicationUser
	attributes, err := postgresClusterPasswordQuery(ctx, db, admin,
		`SELECT (r.rolreplication AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreaterole OR r.rolcreatedb OR r.rolbypassrls)
		 AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members WHERE member = r.oid OR roleid = r.oid)
		 AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_shdepend WHERE refclassid = 'pg_catalog.pg_authid'::pg_catalog.regclass AND refobjid = r.oid))::text
		 FROM pg_catalog.pg_roles r WHERE r.rolname = '`+user+`'`)
	if err != nil || (attributes != "" && attributes != "true") {
		return unavailable
	}
	role := `"` + user + `"`
	if attributes == "" {
		if _, err := postgresClusterPasswordQuery(ctx, db, admin, "CREATE ROLE "+role+" WITH LOGIN REPLICATION"); err != nil {
			return unavailable
		}
	}
	password := credentials.ReplicationPassword
	input := strings.NewReader(password + "\n" + password + "\n")
	if err := db.exec(ctx, io.Discard, input, "PGPASSWORD", admin, "psql", "--no-psqlrc", "--no-password",
		"--host=127.0.0.1", "--username=postgres", "--dbname=postgres", "--set=ON_ERROR_STOP=1", "--command", "\\password "+role); err != nil {
		return unavailable
	}
	return nil
}

func verifyClusterRestoreReplication(ctx context.Context, db clusterDatabase, credentials ClusterRestoreCredentials) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var verify func(string) (string, error)
	if db.install.App.Key == constant.AppMysqlCluster {
		verify = func(password string) (string, error) {
			return mysqlRestoreReplicationGrants(ctx, db, credentials.ReplicationUser, password)
		}
	} else {
		verify = func(password string) (string, error) {
			return db.result(ctx, "PGPASSWORD", password, "psql", "--no-psqlrc", "--no-password",
				"--dbname=host=127.0.0.1 dbname=postgres replication=true user="+credentials.ReplicationUser,
				"--tuples-only", "--no-align", "--command", "IDENTIFY_SYSTEM")
		}
	}
	result, err := verify(credentials.ReplicationPassword)
	if err != nil || result == "" || (db.install.App.Key == constant.AppMysqlCluster && !strings.Contains(result, "REPLICATION SLAVE")) {
		return buserr.New("ErrClusterRestoreReplicationCredentials")
	}
	if _, err := verify(uuid.NewString()); err == nil {
		return buserr.New("ErrClusterRestoreReplicationCredentials")
	}
	return ctx.Err()
}

func mysqlRestoreReplicationGrants(ctx context.Context, db clusterDatabase, user, password string) (string, error) {
	return db.result(ctx, "MYSQL_PWD", password, "mysql", "--host=127.0.0.1", "--user="+user,
		"--batch", "--skip-column-names", "--execute", "SHOW GRANTS")
}

func guardClusterRestoreCredentials(install model.AppInstall) error {
	_, err := os.Lstat(filepath.Join(install.GetPath(), clusterRestorePendingFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return buserr.New("ErrClusterRestoreCredentialsPending")
}
