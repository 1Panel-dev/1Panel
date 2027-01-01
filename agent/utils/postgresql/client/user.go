package client

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type UserInfo struct {
	Username  string   `json:"username"`
	SuperUser bool     `json:"superUser"`
	Protected bool     `json:"protected"`
	Databases []string `json:"databases"`
}

type UserClient interface {
	ExecSQL(command string, timeout uint) error
	ExecSQLForRows(command string, timeout uint) ([]string, error)
	ExecSQLInDatabase(database, command string, timeout uint) error
	ExecSQLForRowsInDatabase(database, command string, timeout uint) ([]string, error)
}

func ListUsers(cli UserClient) ([]UserInfo, error) {
	rows, err := cli.ExecSQLForRows(`SELECT COALESCE(json_agg(u ORDER BY u.username), '[]'::json)::text FROM (
        SELECT r.rolname AS username, r.rolsuper AS "superUser",
            (r.rolname = current_user OR r.rolname = 'postgres' OR r.rolname LIKE 'pg\_%') AS protected,
            COALESCE((SELECT json_agg(d.datname ORDER BY d.datname) FROM pg_database d
                WHERE NOT d.datistemplate AND EXISTS (
                    SELECT 1 FROM aclexplode(d.datacl) a WHERE a.grantee = r.oid
                )), '[]'::json) AS databases
        FROM pg_roles r WHERE r.rolcanlogin
    ) u`, 300)
	if err != nil {
		return nil, err
	}
	var users []UserInfo
	err = json.Unmarshal([]byte(strings.TrimSpace(strings.Join(rows, "\n"))), &users)
	return users, err
}

func GrantUser(cli UserClient, database, username string, revoke bool) error {
	db, role := QuoteIdentifier(database), QuoteIdentifier(username)
	revokeDB := "REVOKE ALL PRIVILEGES ON DATABASE " + db + " FROM " + role
	if !revoke {
		rows, err := cli.ExecSQLForRows(`SELECT EXISTS (
            SELECT 1 FROM pg_database d CROSS JOIN LATERAL aclexplode(d.datacl) a
            JOIN pg_roles r ON r.oid = a.grantee
            WHERE d.datname = `+QuoteLiteral(database)+` AND r.rolname = `+QuoteLiteral(username)+`
        )::text`, 300)
		if err != nil {
			return err
		}
		var hadDBGrant bool
		if err := json.Unmarshal([]byte(strings.Join(rows, "\n")), &hadDBGrant); err != nil {
			return err
		}
		if err := cli.ExecSQL("GRANT ALL PRIVILEGES ON DATABASE "+db+" TO "+role, 300); err != nil {
			return err
		}
		acl, err := publicSchemaACL(cli, database, username)
		if err == nil && acl.Exists {
			err = cli.ExecSQLInDatabase(database, "GRANT USAGE, CREATE ON SCHEMA public TO "+role, 300)
		}
		if err != nil && !hadDBGrant {
			if rollbackErr := cli.ExecSQL(revokeDB, 300); rollbackErr != nil {
				return fmt.Errorf("%w; rollback database grant: %w", err, rollbackErr)
			}
		}
		return err
	}

	acl, err := publicSchemaACL(cli, database, username)
	if err != nil {
		return err
	}
	if acl.Exists {
		if err := cli.ExecSQLInDatabase(database, "REVOKE USAGE, CREATE ON SCHEMA public FROM "+role, 300); err != nil {
			return err
		}
	}
	if err := cli.ExecSQL(revokeDB, 300); err != nil {
		var restore []string
		if acl.Usage {
			restore = append(restore, "USAGE")
		}
		if acl.Create {
			restore = append(restore, "CREATE")
		}
		if len(restore) > 0 {
			if rollbackErr := cli.ExecSQLInDatabase(database, "GRANT "+strings.Join(restore, ", ")+" ON SCHEMA public TO "+role, 300); rollbackErr != nil {
				return fmt.Errorf("%w; restore public privileges: %w", err, rollbackErr)
			}
		}
		return err
	}
	return nil
}

type schemaACL struct {
	Exists bool
	Usage  bool
	Create bool
}

func publicSchemaACL(cli UserClient, database, username string) (schemaACL, error) {
	var acl schemaACL
	rows, err := cli.ExecSQLForRowsInDatabase(database, `SELECT json_build_object(
        'exists', count(n.oid) > 0,
        'usage', count(*) FILTER (WHERE a.privilege_type = 'USAGE') > 0,
        'create', count(*) FILTER (WHERE a.privilege_type = 'CREATE') > 0
    )::text FROM pg_namespace n
    LEFT JOIN LATERAL aclexplode(n.nspacl) a ON a.grantee = (SELECT oid FROM pg_roles WHERE rolname = `+QuoteLiteral(username)+`)
    WHERE n.nspname = 'public'`, 300)
	if err != nil {
		return acl, err
	}
	err = json.Unmarshal([]byte(strings.Join(rows, "\n")), &acl)
	return acl, err
}

func QuoteIdentifier(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

func QuoteLiteral(value string) string {
	return `E'` + strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `'`, `''`) + `'`
}

func (r *Remote) ExecSQLForRows(command string, timeout uint) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	rows, err := r.Client.QueryContext(ctx, command)
	if err != nil {
		return nil, err
	}
	return scanRows(rows)
}

func scanRows(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var result []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func databaseConnectionString(database string) string {
	return "dbname='" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(database) + "'"
}
