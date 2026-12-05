package repo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"
)

const mysqlRootAccounts = " FROM mysql.user WHERE User = 'root' AND Host IN ('localhost', '%') ORDER BY Host"
const mysqlPasswordSQLMode = "SET SESSION sql_mode = 'NO_BACKSLASH_ESCAPES';\n"

var (
	ErrClusterRedisSourceAuthentication = errors.New("Redis source rejected authentication")
	errClusterDatabaseAccount           = errors.New("invalid cluster database account")
)

var clusterReplicationUserPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func ValidClusterReplicationUserName(user string) bool {
	return clusterReplicationUserPattern.MatchString(user)
}

func (db ClusterDatabase) MySQLRootHosts(ctx context.Context, password string) ([]string, error) {
	rows, err := db.mysql(ctx, password, "SELECT Host"+mysqlRootAccounts)
	return strings.Fields(rows), err
}

func (db ClusterDatabase) MySQLPasswordState(ctx context.Context, password string) (string, error) {
	return db.mysql(ctx, password, "SELECT @@server_uuid, @@read_only, @@super_read_only, @@log_bin, @@session.sql_log_bin")
}

func (db ClusterDatabase) PostgresReplicationState(ctx context.Context, password string) (string, error) {
	return db.postgres(ctx, password, "SELECT system_identifier, pg_is_in_recovery(), EXISTS (SELECT 1 FROM pg_stat_wal_receiver WHERE status = 'streaming') FROM pg_control_system()")
}

func (db ClusterDatabase) RedisSourceInfo(ctx context.Context, host, port, password string) (map[string]string, error) {
	output, err := db.command(ctx, "REDISCLI_AUTH", password, "redis-cli", "--raw", "-h", host, "-p", port, "INFO", "replication").Output()
	response := strings.TrimSpace(string(output))
	var exitErr *exec.ExitError
	if strings.HasPrefix(response, "NOAUTH ") || strings.HasPrefix(response, "WRONGPASS ") || strings.HasPrefix(response, "NOPERM ") ||
		errors.As(err, &exitErr) && strings.HasPrefix(strings.TrimSpace(string(exitErr.Stderr)), "AUTH failed:") {
		return nil, ErrClusterRedisSourceAuthentication
	}
	fields := ParseClusterStatusFields(response)
	if err != nil {
		return nil, fmt.Errorf("read Redis source replication status: %w", err)
	}
	if fields["role"] == "" {
		return nil, errors.New("Redis source did not report a replication role")
	}
	return fields, nil
}

type MySQLRootAccount struct {
	Host   string
	plugin string
}

func (db ClusterDatabase) MySQLRootAccounts(ctx context.Context, password string) ([]MySQLRootAccount, error) {
	rows, err := db.mysql(ctx, password, "SELECT Host, plugin"+mysqlRootAccounts)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(rows, "\n")
	accounts := make([]MySQLRootAccount, 0, len(lines))
	for _, line := range lines {
		host, plugin, ok := strings.Cut(line, "\t")
		if !ok || (host != "%" && host != "localhost") {
			return nil, errClusterDatabaseAccount
		}
		switch plugin {
		case "caching_sha2_password", "mysql_native_password", "sha256_password":
		default:
			return nil, errClusterDatabaseAccount
		}
		accounts = append(accounts, MySQLRootAccount{Host: host, plugin: plugin})
	}
	return accounts, nil
}

func (db ClusterDatabase) ChangeMySQLRootPassword(ctx context.Context, password, newPassword string, accounts []MySQLRootAccount) error {
	quoted := mysqlPasswordLiteral(newPassword)
	clauses := make([]string, 0, len(accounts))
	for _, account := range accounts {
		clauses = append(clauses, "'root'@"+mysqlPasswordLiteral(account.Host)+" IDENTIFIED WITH "+account.plugin+" BY "+quoted)
	}
	return db.execMySQLPasswordSQL(ctx, password, mysqlPasswordSQLMode+"ALTER USER "+strings.Join(clauses, ", ")+";\n")
}

func mysqlPasswordLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func (db ClusterDatabase) execMySQLPasswordSQL(ctx context.Context, password, query string) error {
	return db.exec(ctx, io.Discard, strings.NewReader(query), "MYSQL_PWD", password, "mysql", "--host=127.0.0.1",
		"--user=root", "--batch", "--binary-mode", "--default-character-set=utf8mb4")
}

func (db ClusterDatabase) MySQLReplicationAccount(ctx context.Context, admin, user string) (string, error) {
	if !ValidClusterReplicationUserName(user) {
		return "", errClusterDatabaseAccount
	}
	return db.mysql(ctx, admin, "SELECT CONCAT(Host, ',', Repl_slave_priv, ',', Super_priv) FROM mysql.user WHERE User = '"+user+"'")
}

func (db ClusterDatabase) MySQLReplicationAccountGrants(ctx context.Context, admin, user string) (string, error) {
	if !ValidClusterReplicationUserName(user) {
		return "", errClusterDatabaseAccount
	}
	return db.mysql(ctx, admin, "SHOW GRANTS FOR '"+user+"'@'%'")
}

func (db ClusterDatabase) MySQLReplicationLoginGrants(ctx context.Context, user, password string) (string, error) {
	return db.result(ctx, "MYSQL_PWD", password, "mysql", "--host=127.0.0.1", "--user="+user,
		"--batch", "--skip-column-names", "--execute", "SHOW GRANTS")
}

type MySQLReplicationAccountAction uint8

const (
	MySQLGrantReplication MySQLReplicationAccountAction = iota
	MySQLCreateReplicationAccount
	MySQLChangeReplicationPassword
)

func (db ClusterDatabase) SaveMySQLReplicationAccount(ctx context.Context, admin, user, password string, action MySQLReplicationAccountAction) error {
	if !ValidClusterReplicationUserName(user) {
		return errClusterDatabaseAccount
	}
	account := "'" + user + "'@'%'"
	query := mysqlPasswordSQLMode
	switch action {
	case MySQLCreateReplicationAccount:
		query += "CREATE USER " + account + " IDENTIFIED BY " + mysqlPasswordLiteral(password) + ";\n"
	case MySQLChangeReplicationPassword:
		query += "ALTER USER " + account + " IDENTIFIED BY " + mysqlPasswordLiteral(password) + ";\n"
	case MySQLGrantReplication:
		// The caller verified ownership of the partially configured account.
	default:
		return errClusterDatabaseAccount
	}
	query += "GRANT REPLICATION SLAVE ON *.* TO " + account + ";\n"
	return db.execMySQLPasswordSQL(ctx, admin, query)
}

func (db ClusterDatabase) PostgresReplicationRole(ctx context.Context, admin, user string) (string, error) {
	if !ValidClusterReplicationUserName(user) {
		return "", errClusterDatabaseAccount
	}
	return db.postgres(ctx, admin,
		`SELECT (r.rolreplication AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreaterole OR r.rolcreatedb OR r.rolbypassrls)
		 AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members WHERE member = r.oid OR roleid = r.oid)
		 AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_shdepend WHERE refclassid = 'pg_catalog.pg_authid'::pg_catalog.regclass AND refobjid = r.oid))::text
		 FROM pg_catalog.pg_roles r WHERE r.rolname = '`+user+`'`)
}

func (db ClusterDatabase) CreatePostgresReplicationRole(ctx context.Context, admin, user string) error {
	if !ValidClusterReplicationUserName(user) {
		return errClusterDatabaseAccount
	}
	_, err := db.postgres(ctx, admin, `CREATE ROLE "`+user+`" WITH LOGIN REPLICATION`)
	return err
}

func (db ClusterDatabase) ChangePostgresPassword(ctx context.Context, admin, user, password string) error {
	command := "\\password"
	if user != "" {
		if !ValidClusterReplicationUserName(user) {
			return errClusterDatabaseAccount
		}
		command += ` "` + user + `"`
	}
	input := strings.NewReader(password + "\n" + password + "\n")
	return db.exec(ctx, io.Discard, input, "PGPASSWORD", admin, "psql", "--no-psqlrc", "--no-password",
		"--host=127.0.0.1", "--username=postgres", "--dbname=postgres", "--set=ON_ERROR_STOP=1", "--command", command)
}

func (db ClusterDatabase) PostgresReplicationIdentity(ctx context.Context, user, password string) (string, error) {
	if !ValidClusterReplicationUserName(user) {
		return "", errClusterDatabaseAccount
	}
	return db.result(ctx, "PGPASSWORD", password, "psql", "--no-psqlrc", "--no-password",
		"--dbname=host=127.0.0.1 dbname=postgres replication=true user="+user,
		"--tuples-only", "--no-align", "--command", "IDENTIFY_SYSTEM")
}
