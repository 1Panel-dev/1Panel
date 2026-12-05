package repo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/google/uuid"
)

var (
	ErrClusterDatabaseContainer   = errors.New("invalid cluster database container")
	ErrClusterDatabaseEnvironment = errors.New("invalid cluster database environment")
	ErrClusterDatabaseEngine      = errors.New("unsupported cluster database engine")
)

type ClusterDatabaseCommandError struct {
	Command string
	Err     error
}

func (e *ClusterDatabaseCommandError) Error() string { return e.Command + ": " + e.Err.Error() }
func (e *ClusterDatabaseCommandError) Unwrap() error { return e.Err }

type ClusterDatabase struct {
	Install    model.AppInstall
	env        map[string]string
	dockerHost string
}

func NewClusterDatabase(install model.AppInstall) (ClusterDatabase, error) {
	name := install.ContainerName
	if name == "" || strings.ContainsAny(name, ", \r\n\t") || strings.HasPrefix(name, "-") {
		return ClusterDatabase{}, ErrClusterDatabaseContainer
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(install.Env), &raw); err != nil {
		return ClusterDatabase{}, fmt.Errorf("%w: %w", ErrClusterDatabaseEnvironment, err)
	}
	values := make(map[string]string)
	for key, value := range raw {
		if s, ok := value.(string); ok {
			values[key] = s
		}
	}
	return ClusterDatabase{Install: install, env: values}, nil
}

func (db ClusterDatabase) WithContainer(name, dockerHost string) ClusterDatabase {
	db.Install.ContainerName = name
	db.dockerHost = dockerHost
	return db
}

func (db ClusterDatabase) Env(key string) string {
	return db.env[key]
}

func (db ClusterDatabase) AdminPassword() string {
	if db.Install.App.Key == constant.AppRedisCluster {
		return db.env["PANEL_REDIS_ROOT_PASSWORD"]
	}
	return db.env["PANEL_DB_ROOT_PASSWORD"]
}

func (db ClusterDatabase) command(ctx context.Context, credential, secret string, args ...string) *exec.Cmd {
	dockerArgs := []string{"exec", "-i"}
	if credential != "" {
		dockerArgs = append(dockerArgs, "-e", credential)
	}
	dockerArgs = append(dockerArgs, db.Install.ContainerName)
	dockerArgs = append(dockerArgs, args...)
	command := exec.CommandContext(ctx, "docker", dockerArgs...)
	if credential != "" {
		command.Env = append(command.Environ(), credential+"="+secret)
	}
	if db.dockerHost != "" {
		command.Env = append(command.Environ(), "DOCKER_HOST="+db.dockerHost, "DOCKER_CONTEXT=")
	}
	return command
}

func (db ClusterDatabase) exec(ctx context.Context, out io.Writer, input io.Reader, credential, secret string, args ...string) error {
	command := db.command(ctx, credential, secret, args...)
	command.Stdout, command.Stdin = out, input
	if err := command.Run(); err != nil {
		return &ClusterDatabaseCommandError{Command: args[0], Err: err}
	}
	return nil
}

func (db ClusterDatabase) result(ctx context.Context, credential, secret string, args ...string) (string, error) {
	var output bytes.Buffer
	err := db.exec(ctx, &output, nil, credential, secret, args...)
	return strings.TrimSpace(output.String()), err
}

func (db ClusterDatabase) mysql(ctx context.Context, password, query string) (string, error) {
	return db.result(ctx, "MYSQL_PWD", password, "mysql", "--host=127.0.0.1", "--user=root",
		"--batch", "--skip-column-names", "--execute", query)
}

func (db ClusterDatabase) postgres(ctx context.Context, password, query string) (string, error) {
	return db.result(ctx, "PGPASSWORD", password, "psql", "--no-password", "--host=127.0.0.1", "--username=postgres",
		"--dbname=postgres", "--no-psqlrc", "--tuples-only", "--no-align", "--command", query)
}

func (db ClusterDatabase) redis(ctx context.Context, password string, args ...string) (string, error) {
	return db.result(ctx, "REDISCLI_AUTH", password, append([]string{"redis-cli", "--raw"}, args...)...)
}

func (db ClusterDatabase) Probe(ctx context.Context, password string) (bool, error) {
	switch db.Install.App.Key {
	case constant.AppMysqlCluster:
		value, err := db.mysql(ctx, password, "SELECT 1")
		return value == "1", err
	case constant.AppPostgresqlCluster:
		value, err := db.postgres(ctx, password, "SELECT 1")
		return value == "1", err
	case constant.AppRedisCluster:
		return db.PingRedis(ctx, password)
	}
	return false, nil
}

func (db ClusterDatabase) Version(ctx context.Context, password string) (string, error) {
	switch db.Install.App.Key {
	case constant.AppMysqlCluster:
		query := MySQLReplicationQuery(func(ctx context.Context, statement string) (string, error) {
			return db.mysql(ctx, password, statement)
		})
		return query.Version(ctx)
	case constant.AppPostgresqlCluster:
		return db.postgres(ctx, password, "SHOW server_version")
	case constant.AppRedisCluster:
		info, err := db.redis(ctx, password, "INFO", "server")
		for _, line := range strings.Split(info, "\n") {
			if version, ok := strings.CutPrefix(line, "redis_version:"); ok {
				return strings.TrimSpace(version), err
			}
		}
		return "", err
	}
	return "", ErrClusterDatabaseEngine
}

func (db ClusterDatabase) DataDirectory(ctx context.Context) (string, error) {
	password := db.AdminPassword()
	switch db.Install.App.Key {
	case constant.AppMysqlCluster:
		return db.mysql(ctx, password, "SELECT @@datadir")
	case constant.AppPostgresqlCluster:
		return db.postgres(ctx, password, "SHOW data_directory")
	case constant.AppRedisCluster:
		output, err := db.RedisConfig(ctx, password, "dir")
		return strings.TrimPrefix(output, "dir\n"), err
	}
	return "", ErrClusterDatabaseEngine
}

func (db ClusterDatabase) MySQLReplication() MySQLReplicationQuery {
	return func(ctx context.Context, statement string) (string, error) {
		return db.mysql(ctx, db.AdminPassword(), statement)
	}
}

func (db ClusterDatabase) MySQLReplicaStatus(ctx context.Context, template, password string) (string, bool, error) {
	query := MySQLReplicationQuery(func(ctx context.Context, statement string) (string, error) {
		return db.result(ctx, "MYSQL_PWD", password, "mysql", "--host=127.0.0.1", "--user=root",
			"--batch", "--vertical", "--column-names", "--execute", statement)
	})
	return query.Status(ctx, template)
}

func (db ClusterDatabase) MySQLSourceIdentity(ctx context.Context, host string, port int, user, password string, options []string) (string, error) {
	args := []string{"mysql", "--no-defaults", "--protocol=TCP", "--connect-timeout=3",
		"--host=" + host, "--port=" + strconv.Itoa(port), "--user=" + user, "--batch", "--skip-column-names"}
	args = append(args, options...)
	query := MySQLReplicationQuery(func(ctx context.Context, statement string) (string, error) {
		return db.result(ctx, "MYSQL_PWD", password, append(args, "--execute="+statement)...)
	})
	return query.ServerIdentity(ctx)
}

func (db ClusterDatabase) PostgresRecovery(ctx context.Context) (string, error) {
	return db.postgres(ctx, db.AdminPassword(), "SELECT pg_is_in_recovery()")
}

func (db ClusterDatabase) PostgresPrimaryVersion(ctx context.Context) (string, error) {
	return db.postgres(ctx, db.AdminPassword(), "SELECT current_setting('server_version') WHERE NOT pg_is_in_recovery()")
}

func (db ClusterDatabase) MySQLRuntime(ctx context.Context) (string, error) {
	return db.mysql(ctx, db.AdminPassword(), "SELECT VERSION(), @@server_uuid, @@read_only, @@super_read_only, @@log_bin, @@datadir")
}

func (db ClusterDatabase) PostgresRuntime(ctx context.Context) (string, error) {
	return db.postgres(ctx, db.AdminPassword(), "SELECT current_setting('server_version'), system_identifier, pg_is_in_recovery(), current_setting('data_directory') FROM pg_control_system()")
}

func (db ClusterDatabase) PingRedis(ctx context.Context, password string) (bool, error) {
	value, err := db.redis(ctx, password, "PING")
	return value == "PONG", err
}

func (db ClusterDatabase) RedisInfo(ctx context.Context, password string, section ...string) (map[string]string, error) {
	value, err := db.redis(ctx, password, append([]string{"INFO"}, section...)...)
	return ParseClusterStatusFields(value), err
}

func (db ClusterDatabase) RedisConfig(ctx context.Context, password, key string) (string, error) {
	return db.redis(ctx, password, "CONFIG", "GET", key)
}

func (db ClusterDatabase) RedisRole(ctx context.Context) (string, error) {
	value, err := db.redis(ctx, db.AdminPassword(), "ROLE")
	line, _, _ := strings.Cut(value, "\n")
	return strings.TrimSpace(line), err
}

func ParseClusterStatusFields(result string) map[string]string {
	fields := make(map[string]string)
	for _, line := range strings.Split(result, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok {
			fields[key] = strings.TrimSpace(value)
		}
	}
	return fields
}

func (db ClusterDatabase) MySQLNonInnoDBTableCount(ctx context.Context) (string, error) {
	return db.mysql(ctx, db.AdminPassword(), "SELECT COUNT(*) FROM information_schema.tables WHERE TABLE_TYPE = 'BASE TABLE' AND TABLE_SCHEMA NOT IN ('mysql','information_schema','performance_schema','sys') AND ENGINE <> 'InnoDB'")
}

func (db ClusterDatabase) PostgresCustomTablespaceCount(ctx context.Context) (string, error) {
	return db.postgres(ctx, db.AdminPassword(), "SELECT COUNT(*) FROM pg_tablespace WHERE spcname NOT IN ('pg_default','pg_global')")
}

func (db ClusterDatabase) DumpMySQL(ctx context.Context, out io.Writer) error {
	return db.exec(ctx, out, nil, "MYSQL_PWD", db.AdminPassword(),
		"mysqldump", "--host=127.0.0.1", "--user=root", "--single-transaction", "--all-databases",
		"--no-tablespaces", "--set-gtid-purged=OFF", "--routines", "--events", "--triggers", "--flush-privileges")
}

func (db ClusterDatabase) DumpPostgres(ctx context.Context, out io.Writer, user, password string) error {
	return db.exec(ctx, out, nil, "PGPASSWORD", password,
		"pg_basebackup", "--host=127.0.0.1", "--username="+user, "--no-password", "--format=tar",
		"--pgdata=-", "--wal-method=fetch", "--no-manifest")
}

func (db ClusterDatabase) DumpRedis(ctx context.Context, out io.Writer) error {
	temp := "/tmp/1panel-ha-" + uuid.NewString() + ".rdb"
	defer func() {
		clean, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = db.exec(clean, io.Discard, nil, "", "", "rm", "-f", temp)
	}()
	if err := db.exec(ctx, io.Discard, nil, "REDISCLI_AUTH", db.AdminPassword(), "redis-cli", "--rdb", temp); err != nil {
		return err
	}
	return db.exec(ctx, out, nil, "", "", "cat", temp)
}

func (db ClusterDatabase) ImportMySQL(ctx context.Context, input io.Reader) error {
	return db.exec(ctx, io.Discard, input, "MYSQL_PWD", db.AdminPassword(),
		"mysql", "--host=127.0.0.1", "--user=root", "--binary-mode=1")
}
