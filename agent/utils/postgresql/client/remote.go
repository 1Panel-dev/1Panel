package client

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/utils/cmd"
	"github.com/docker/docker/api/types/image"
	"github.com/pkg/errors"

	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/1Panel-dev/1Panel/agent/utils/files"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const maxPgDumpStderrCapture = 64 * 1024

var pgDumpMagic = []byte("PGDMP")

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit > 0 && b.buf.Len() >= b.limit {
		b.truncated += len(p)
		return len(p), nil
	}
	if b.limit > 0 && b.buf.Len()+len(p) > b.limit {
		keep := b.limit - b.buf.Len()
		_, _ = b.buf.Write(p[:keep])
		b.truncated += len(p) - keep
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *limitedBuffer) String() string {
	if b.truncated == 0 {
		return b.buf.String()
	}
	return fmt.Sprintf("%s\n... truncated %d bytes ...", b.buf.String(), b.truncated)
}

type Remote struct {
	Client   *sql.DB
	From     string
	Database string
	User     string
	Password string
	Address  string
	Port     uint
}

func NewRemote(db Remote) *Remote {
	return &db
}
func (r *Remote) Create(info CreateInfo) error {
	if err := r.ExecSQL("CREATE DATABASE "+QuoteIdentifier(info.Name), info.Timeout); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "already exists") {
			return buserr.New("ErrDatabaseIsExist")
		}
		return err
	}
	if info.Username == "" {
		return nil
	}
	var err error
	if info.ExistingUser {
		if !info.SuperUser {
			err = GrantUser(r, info.Name, info.Username, false)
		}
	} else {
		err = r.CreateUser(info, false)
	}
	if err != nil {
		if cleanupErr := r.ExecSQL("DROP DATABASE "+QuoteIdentifier(info.Name), info.Timeout); cleanupErr != nil {
			return fmt.Errorf("%w; cleanup database: %v", err, cleanupErr)
		}
		return err
	}
	return nil
}

func (r *Remote) CreateUser(info CreateInfo, withDeleteDB bool) error {
	privileges := "NOSUPERUSER"
	if info.SuperUser {
		privileges = "SUPERUSER"
	}
	statement := "CREATE USER " + QuoteIdentifier(info.Username) + " WITH " + privileges + " PASSWORD " + QuoteLiteral(info.Password)
	if err := r.ExecSQL(statement, info.Timeout); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "already exists") {
			return buserr.New("ErrUserIsExist")
		}
		return err
	}
	if info.Name != "" && !info.SuperUser {
		if err := GrantUser(r, info.Name, info.Username, false); err != nil {
			if cleanupErr := r.ExecSQL("DROP USER "+QuoteIdentifier(info.Username), info.Timeout); cleanupErr != nil {
				return fmt.Errorf("%w; cleanup user: %v", err, cleanupErr)
			}
			return err
		}
	}
	return nil
}

func (r *Remote) Delete(info DeleteInfo) error {
	if len(info.Name) != 0 {
		inUse, err := r.isDatabaseInUse(info.Name, info.Timeout)
		if err != nil && !info.ForceDelete {
			return fmt.Errorf("check database connections failed, err: %v", err)
		}
		if inUse && !info.ForceDelete {
			return buserr.WithDetail("ErrInUsed", info.Name, nil)
		}
		dropSql := "DROP DATABASE " + QuoteIdentifier(info.Name)
		if err := r.ExecSQL(dropSql, info.Timeout); err != nil && !info.ForceDelete {
			return fmt.Errorf("drop database failed, err: %v", err)
		}
	}
	if info.Username == "" {
		return nil
	}
	dropSql := "DROP USER " + QuoteIdentifier(info.Username)
	if err := r.ExecSQL(dropSql, info.Timeout); err != nil && !info.ForceDelete {
		return fmt.Errorf("drop user failed, err: %v", err)
	}
	return nil
}

func (r *Remote) isDatabaseInUse(name string, timeout uint) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()

	var count int
	if err := r.Client.QueryRowContext(
		ctx,
		"SELECT COUNT(*) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()",
		name,
	).Scan(&count); err != nil {
		return false, err
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return false, buserr.New("ErrExecTimeOut")
	}
	return count > 0, nil
}

func (r *Remote) ChangePrivileges(info Privileges) error {
	super := "SUPERUSER"
	if !info.SuperUser {
		super = "NOSUPERUSER"
	}
	return r.ExecSQL("ALTER USER "+QuoteIdentifier(info.Username)+" WITH "+super, info.Timeout)
}

func (r *Remote) ChangePassword(info PasswordChangeInfo) error {
	return r.ExecSQL("ALTER USER "+QuoteIdentifier(info.Username)+" WITH PASSWORD "+QuoteLiteral(info.Password), info.Timeout)
}

func (r *Remote) Backup(info BackupInfo) error {
	if cmd.CheckIllegal(r.Password, r.Address, r.User) {
		return buserr.New("ErrCmdIllegal")
	}
	imageTag, err := loadImageTag(info.Database)
	if err != nil {
		return err
	}
	info.Task.Log(i18n.GetWithName("RemoteBackup", imageTag))
	fileOp := files.NewFileOp()
	if !fileOp.Stat(info.TargetDir) {
		if err := os.MkdirAll(info.TargetDir, os.ModePerm); err != nil {
			return fmt.Errorf("mkdir %s failed, err: %v", info.TargetDir, err)
		}
	}
	fileNameItem := info.TargetDir + "/" + strings.TrimSuffix(info.FileName, ".gz")
	backupFile, err := os.OpenFile(fileNameItem, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.ModePerm)
	if err != nil {
		return err
	}
	backupFileClosed := false
	defer func() {
		if !backupFileClosed {
			_ = backupFile.Close()
		}
	}()
	backupCommand := exec.Command(
		"docker",
		"run", "--rm", "--net=host", "-i",
		"-e", "PGPASSWORD="+r.Password,
		imageTag,
		"pg_dump",
		"-h", r.Address,
		"-p", fmt.Sprintf("%d", r.Port),
		"--no-owner",
		"-Fc",
		"-U", r.User,
		"-d", databaseConnectionString(info.Name),
	)
	backupCommand.Stdout = backupFile
	stderr := &limitedBuffer{limit: maxPgDumpStderrCapture}
	backupCommand.Stderr = stderr
	if err := backupCommand.Run(); err != nil {
		return fmt.Errorf("backup failed, stderr: %s, err: %v", strings.TrimSpace(stderr.String()), err)
	}
	if err := backupFile.Close(); err != nil {
		return fmt.Errorf("close backup file failed, err: %v", err)
	}
	backupFileClosed = true

	b := make([]byte, len(pgDumpMagic))
	handle, err := os.OpenFile(fileNameItem, os.O_RDONLY, os.ModePerm)
	if err != nil {
		return fmt.Errorf("backup file not found,err:%v", err)
	}
	defer handle.Close()
	if _, err := io.ReadFull(handle, b); err != nil {
		return fmt.Errorf("read backup header failed, stderr: %s, err: %v", strings.TrimSpace(stderr.String()), err)
	}
	if !bytes.Equal(b, pgDumpMagic) {
		return fmt.Errorf("backup failed, invalid pg dump header: %q, stderr: %s", string(b), strings.TrimSpace(stderr.String()))
	}

	gzipCmd := exec.Command("gzip", fileNameItem)
	stdout, err := gzipCmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("gzip file %s failed, stdout: %v, err: %v", strings.TrimSuffix(info.FileName, ".gz"), string(stdout), err)
	}
	return nil
}

func (r *Remote) Recover(info RecoverInfo) error {
	if cmd.CheckIllegal(r.Password, r.Address, r.User) {
		return buserr.New("ErrCmdIllegal")
	}
	imageTag, err := loadImageTag(info.Database)
	if err != nil {
		return err
	}
	info.Task.Log(i18n.GetWithName("RemoteRecover", imageTag))
	restoreFile, err := os.Open(info.SourceFile)
	if err != nil {
		return err
	}
	defer restoreFile.Close()
	var restoreReader io.Reader = restoreFile
	if strings.HasSuffix(info.SourceFile, ".sql.gz") {
		gzipReader, err := gzip.NewReader(restoreFile)
		if err != nil {
			return err
		}
		defer gzipReader.Close()
		restoreReader = gzipReader
	}
	recoverCommand := exec.Command(
		"docker",
		"run", "--rm", "--net=host", "-i",
		"-e", "PGPASSWORD="+r.Password,
		imageTag,
		"pg_restore",
		"-h", r.Address,
		"-p", fmt.Sprintf("%d", r.Port),
		"--verbose",
		"--clean",
		"-Fc",
		"-c",
		"--if-exists",
		"-U", r.User,
		"-d", databaseConnectionString(info.Name),
	)
	if !info.RestorePermissions {
		recoverCommand.Args = append(recoverCommand.Args, "--no-owner", "--no-privileges")
		if info.Username != "" {
			recoverCommand.Args = append(recoverCommand.Args, "--role="+info.Username)
		}
	}
	recoverCommand.Stdin = restoreReader
	logWriter := info.Task.Logger.Writer()
	defer logWriter.Close()
	stderr := &limitedBuffer{limit: maxPgDumpStderrCapture}
	recoverCommand.Stdout = logWriter
	recoverCommand.Stderr = io.MultiWriter(logWriter, stderr)
	if err := recoverCommand.Run(); err != nil {
		return fmt.Errorf("recover database %s failed, stderr: %s, err: %w", info.Name, strings.TrimSpace(stderr.String()), err)
	}

	return nil
}

func (r *Remote) SyncDB() ([]SyncDBInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()

	var datas []SyncDBInfo
	rows, err := r.Client.QueryContext(ctx, "SELECT datname FROM pg_database;")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var dbName string
		if err := rows.Scan(&dbName); err != nil {
			return nil, err
		}
		if len(dbName) == 0 || dbName == "template1" || dbName == "template0" || dbName == r.User {
			continue
		}
		datas = append(datas, SyncDBInfo{Name: dbName, From: r.From, PostgresqlName: r.Database})
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, buserr.New("ErrExecTimeOut")
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return datas, nil
}

func (r *Remote) Close() {
	_ = r.Client.Close()
}

func OpenDatabase(address string, port uint, user, password, database string) (*sql.DB, error) {
	// pgx strips leading slashes from the URL path.
	u := url.URL{
		Scheme: "postgres", User: url.UserPassword(user, password),
		Host:     net.JoinHostPort(address, fmt.Sprint(port)),
		RawQuery: url.Values{"database": {database}, "sslmode": {"disable"}}.Encode(),
	}
	return sql.Open("pgx", u.String())
}

func (r *Remote) withDatabase(database string, timeout uint, run func(context.Context, *sql.Conn) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()
	db, err := OpenDatabase(r.Address, r.Port, r.User, r.Password, database)
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)
	conn, err := db.Conn(ctx)
	if err == nil {
		defer conn.Close()
		if err = conn.PingContext(ctx); err == nil {
			err = run(ctx, conn)
		}
	}
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return buserr.New("ErrExecTimeOut")
	}
	return err
}

func (r *Remote) ExecSQLInDatabase(database, command string, timeout uint) error {
	return r.withDatabase(database, timeout, func(ctx context.Context, conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, command)
		return err
	})
}

func (r *Remote) ExecSQLForRowsInDatabase(database, command string, timeout uint) ([]string, error) {
	var result []string
	err := r.withDatabase(database, timeout, func(ctx context.Context, conn *sql.Conn) error {
		rows, err := conn.QueryContext(ctx, command)
		if err != nil {
			return err
		}
		result, err = scanRows(rows)
		return err
	})
	return result, err
}

func (r *Remote) ExecSQL(command string, timeout uint) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Second)
	defer cancel()

	if _, err := r.Client.ExecContext(ctx, command); err != nil {
		return err
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return buserr.New("ErrExecTimeOut")
	}

	return nil
}

func loadImageTag(database string) (string, error) {
	var db model.Database
	if err := global.DB.Model(&model.Database{}).Where("name = ?", database).First(&db).Error; err != nil {
		return "", fmt.Errorf("load database %s info failed, err: %v", database, err)
	}

	client, err := docker.NewDockerClient()
	if err != nil {
		return "", fmt.Errorf("create docker client failed, err: %v", err)
	}
	defer client.Close()
	images, _ := client.ImageList(context.Background(), image.ListOptions{})
	for _, image := range images {
		for _, tag := range image.RepoTags {
			if strings.HasPrefix(tag, "postgres:"+strings.TrimSuffix(db.Version, "x")) {
				return tag, nil
			}
		}
	}
	return "postgres:" + strings.ReplaceAll(db.Version, ".x", "-alpine"), nil
}
