package client

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"
)

var errRowsInterrupted = errors.New("result stream interrupted")

type interruptedRowsConn struct {
	execCount int
}

func (c *interruptedRowsConn) Connect(context.Context) (driver.Conn, error) { return c, nil }
func (c *interruptedRowsConn) Driver() driver.Driver                        { return nil }
func (c *interruptedRowsConn) Prepare(string) (driver.Stmt, error)          { return nil, driver.ErrSkip }
func (c *interruptedRowsConn) Close() error                                 { return nil }
func (c *interruptedRowsConn) Begin() (driver.Tx, error)                    { return nil, driver.ErrSkip }

func (c *interruptedRowsConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	switch {
	case strings.Contains(query, "INFORMATION_SCHEMA.COLLATIONS"):
		return &testRemoteRows{columns: []string{"charset", "collation"}, row: []driver.Value{"utf8mb4", "utf8mb4_bin"}, end: errRowsInterrupted}, nil
	case strings.Contains(query, "from mysql.user"):
		return &testRemoteRows{columns: []string{"host"}, row: []driver.Value{"localhost"}, end: errRowsInterrupted}, nil
	case strings.Contains(query, "information_schema.SCHEMATA"):
		return &testRemoteRows{columns: []string{"name", "charset", "collation"}, row: []driver.Value{"testdb", "utf8mb4", "utf8mb4_bin"}, end: io.EOF}, nil
	case strings.Contains(query, "from mysql.db"):
		return &testRemoteRows{columns: []string{"user", "host"}, row: []driver.Value{"testuser", "localhost"}, end: errRowsInterrupted}, nil
	default:
		return nil, errors.New("unexpected query in remote rows test")
	}
}

func (c *interruptedRowsConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	c.execCount++
	return driver.RowsAffected(1), nil
}

type testRemoteRows struct {
	columns []string
	row     []driver.Value
	end     error
}

func (r *testRemoteRows) Columns() []string { return r.columns }
func (r *testRemoteRows) Close() error      { return nil }
func (r *testRemoteRows) Next(dest []driver.Value) error {
	if r.row == nil {
		return r.end
	}
	copy(dest, r.row)
	r.row = nil
	return nil
}

func newInterruptedRemote(t *testing.T) (*Remote, *interruptedRowsConn) {
	t.Helper()
	conn := new(interruptedRowsConn)
	db := sql.OpenDB(conn)
	t.Cleanup(func() { _ = db.Close() })
	return &Remote{Client: db}, conn
}

func TestRemoteReportsRowIterationError(t *testing.T) {
	t.Run("collations", func(t *testing.T) {
		remote, _ := newInterruptedRemote(t)
		got, err := remote.LoadFormatCollation(3)
		if !errors.Is(err, errRowsInterrupted) || len(got) != 0 {
			t.Fatalf("collations = %v, %v; want no results and %v", got, err, errRowsInterrupted)
		}
	})
	t.Run("root hosts", func(t *testing.T) {
		remote, _ := newInterruptedRemote(t)
		got, err := remote.ExecSQLForHosts(3)
		if !errors.Is(err, errRowsInterrupted) || len(got) != 0 {
			t.Fatalf("root hosts = %v, %v; want no results and %v", got, err, errRowsInterrupted)
		}
	})
	t.Run("sync permissions", func(t *testing.T) {
		remote, _ := newInterruptedRemote(t)
		got, err := remote.SyncDB("8.0")
		if !errors.Is(err, errRowsInterrupted) || len(got) != 0 {
			t.Fatalf("synced databases = %v, %v; want no results and %v", got, err, errRowsInterrupted)
		}
	})
}

func TestRemoteRootPasswordChangeStopsOnHostIterationError(t *testing.T) {
	remote, conn := newInterruptedRemote(t)
	err := remote.ChangePassword(PasswordChangeInfo{Username: "root", Version: "8.0", Timeout: 3})
	if !errors.Is(err, errRowsInterrupted) || conn.execCount != 0 {
		t.Fatalf("change password error = %v, statements executed = %d; want %v and no statements", err, conn.execCount, errRowsInterrupted)
	}
}
