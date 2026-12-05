package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
)

type ClusterReplicationProbe struct {
	InstallID uint   `json:"installId" validate:"required"`
	App       string `json:"app" validate:"required"`
}

type MySQLReplicationSnapshot struct {
	ReplicaUUID string `json:"replicaUuid"`
	SourceUUID  string `json:"sourceUuid"`
	ChannelHash string `json:"channelHash"`
	ObservedAt  int64  `json:"observedAt"`
	ErrorAt     int64  `json:"errorAt"`
}

type MySQLReplicationResume struct {
	InstallID   uint                     `json:"installId" validate:"required"`
	SourceUUID  string                   `json:"sourceUuid" validate:"required"`
	Snapshot    MySQLReplicationSnapshot `json:"snapshot"`
	ErrorAfter  int64                    `json:"errorAfter" validate:"required"`
	ErrorBefore int64                    `json:"errorBefore" validate:"required"`
}

type MySQLReplicationResumeResult struct {
	Started       bool `json:"started"`
	SourcePending bool `json:"sourcePending"`
}

var errMySQLReplicationSourcePending = errors.New("mysql replication source is not reachable from the replica")

func ProbeClusterReplicationPrimary(ctx context.Context, req ClusterReplicationProbe) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	db, err := clusterReplicationDatabase(req.InstallID, req.App, "master")
	if err != nil {
		return "", err
	}
	switch req.App {
	case constant.AppMysqlCluster:
		if identity, ready := db.MySQLReplication().PrimaryIdentity(ctx); ready {
			return identity, nil
		}
	case constant.AppPostgresqlCluster:
		if recovery, err := db.PostgresRecovery(ctx); err == nil && recovery == "f" {
			return "ready", nil
		}
	case constant.AppRedisCluster:
		password := db.AdminPassword()
		if ready, err := db.PingRedis(ctx, password); err == nil && ready {
			if info, err := db.RedisInfo(ctx, password, "replication"); err == nil && info["role"] == "master" {
				return "ready", nil
			}
		}
	}
	return "", buserr.WithName("ErrClusterUpgradeRuntime", db.Install.Name)
}

func clusterReplicationDatabase(id uint, app, role string) (repo.ClusterDatabase, error) {
	install, err := appInstallRepo.GetFirst(repo.WithByID(id))
	if err != nil {
		return repo.ClusterDatabase{}, err
	}
	_, actualRole := clusterTemplateRole(install.Version)
	if install.App.Key != app || actualRole != role {
		return repo.ClusterDatabase{}, buserr.New("ErrInvalidParams")
	}
	db, err := repo.NewClusterDatabase(install)
	return db, clusterDatabaseError(err)
}

type mysqlReplicaChannel struct {
	fields map[string]string
	legacy bool
}

func (c mysqlReplicaChannel) source(field string) string {
	if c.legacy {
		return c.fields["Master_"+field]
	}
	return c.fields["Source_"+field]
}

func (c mysqlReplicaChannel) running(thread string) string {
	if c.legacy {
		return c.fields["Slave_"+thread+"_Running"]
	}
	return c.fields["Replica_"+thread+"_Running"]
}

func (c mysqlReplicaChannel) fingerprint() string {
	values := []string{c.fields["Channel_Name"], c.fields["Connect_Retry"], c.fields["Network_Namespace"],
		c.fields["Auto_Position"], c.fields["Source_Connection_Auto_Failover"],
		c.fields["Get_Source_public_key"], c.fields["Get_Master_public_key"]}
	for _, field := range []string{"Host", "Port", "User", "UUID", "Retry_Count", "Bind",
		"SSL_Allowed", "SSL_CA_File", "SSL_CA_Path", "SSL_Cert", "SSL_Key", "SSL_Cipher",
		"SSL_Verify_Server_Cert", "SSL_Crl", "SSL_Crlpath", "TLS_Version", "TLS_Ciphersuites", "public_key_path"} {
		values = append(values, c.source(field))
	}
	sum := sha256.Sum256([]byte(strings.Join(values, "\x00")))
	return hex.EncodeToString(sum[:])
}

func readMySQLReplicaChannel(ctx context.Context, db repo.ClusterDatabase) (mysqlReplicaChannel, error) {
	status, legacy, err := db.MySQLReplicaStatus(ctx, db.Install.Version, db.AdminPassword())
	if err != nil {
		return mysqlReplicaChannel{}, clusterDatabaseError(err)
	}
	channel := mysqlReplicaChannel{fields: repo.ParseClusterStatusFields(status), legacy: legacy}
	name, hasChannel := channel.fields["Channel_Name"]
	if strings.Count(status, ". row ") != 1 || !hasChannel || name != "" ||
		channel.source("Host") == "" || channel.source("UUID") == "" || channel.fields["Source_Connection_Auto_Failover"] == "1" {
		return mysqlReplicaChannel{}, buserr.New("ErrClusterPasswordSourceMismatch")
	}
	return channel, nil
}

func readMySQLReplicationSnapshot(ctx context.Context, db repo.ClusterDatabase, channel mysqlReplicaChannel) (MySQLReplicationSnapshot, error) {
	observation, ok := db.MySQLReplication().ObserveReplica(ctx)
	if !ok || !observation.ReadOnly {
		return MySQLReplicationSnapshot{}, buserr.WithName("ErrClusterUpgradeReplicaNotReady", db.Install.Name)
	}
	return MySQLReplicationSnapshot{
		ReplicaUUID: observation.UUID, SourceUUID: channel.source("UUID"), ChannelHash: channel.fingerprint(),
		ObservedAt: observation.ObservedAt, ErrorAt: observation.ErrorAt,
	}, nil
}

func SnapshotMySQLReplication(ctx context.Context, id uint) (*MySQLReplicationSnapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	db, err := clusterReplicationDatabase(id, constant.AppMysqlCluster, "slave")
	if err != nil {
		return nil, err
	}
	channel, err := readMySQLReplicaChannel(ctx, db)
	if err != nil || channel.running("IO") != "Yes" || channel.running("SQL") != "Yes" {
		return nil, err
	}
	snapshot, err := readMySQLReplicationSnapshot(ctx, db, channel)
	return &snapshot, err
}

var mysqlReconnectAttempts = regexp.MustCompile(`^Error reconnecting to source .+\. This was attempt ([1-9][0-9]*)/([1-9][0-9]*),`)
var mysqlLegacyReconnectAttempts = regexp.MustCompile(`^error reconnecting to master .* - retry-time: [0-9]+  retries: ([1-9][0-9]*)$`)

func (c mysqlReplicaChannel) exhaustedReconnects() bool {
	if c.running("IO") != "No" || c.running("SQL") != "Yes" || c.fields["Last_SQL_Errno"] != "0" {
		return false
	}
	switch c.fields["Last_IO_Errno"] {
	case "2003", "2005", "2013", "2055":
	default:
		return false
	}
	limit := c.source("Retry_Count")
	if limit == "" || limit == "0" {
		return false
	}
	message := c.fields["Last_IO_Error"]
	if attempts := mysqlReconnectAttempts.FindStringSubmatch(message); len(attempts) == 3 {
		return limit == attempts[1] && limit == attempts[2]
	}
	if c.legacy {
		attempts := mysqlLegacyReconnectAttempts.FindStringSubmatch(message)
		return len(attempts) == 2 && limit == attempts[1]
	}
	return false
}

func sameMySQLOutage(req MySQLReplicationResume, after MySQLReplicationSnapshot) bool {
	before := req.Snapshot
	return before.ObservedAt > 0 && before.ReplicaUUID != "" && before.ReplicaUUID == after.ReplicaUUID &&
		req.SourceUUID != "" && before.SourceUUID == req.SourceUUID && after.SourceUUID == req.SourceUUID &&
		before.ChannelHash != "" && before.ChannelHash == after.ChannelHash &&
		req.ErrorAfter >= before.ObservedAt && req.ErrorBefore > req.ErrorAfter &&
		after.ErrorAt > req.ErrorAfter && after.ErrorAt <= req.ErrorBefore && after.ErrorAt <= after.ObservedAt
}

func ResumeMySQLReplication(ctx context.Context, req MySQLReplicationResume) (MySQLReplicationResumeResult, error) {
	var result MySQLReplicationResumeResult
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	db, err := clusterReplicationDatabase(req.InstallID, constant.AppMysqlCluster, "slave")
	if err != nil {
		return result, err
	}
	unlock, err := lockClusterDataOperation(db.Install)
	if err != nil {
		return result, err
	}
	defer unlock()
	if err := guardClusterUpgradeRecovery(db.Install); err != nil {
		return result, err
	}
	if err := guardClusterRestore(db.Install); err != nil {
		return result, err
	}
	if err := guardClusterRestoreCredentials(db.Install); err != nil {
		return result, err
	}
	channel, err := readMySQLReplicaChannel(ctx, db)
	if err != nil || !channel.exhaustedReconnects() {
		return result, err
	}
	after, err := readMySQLReplicationSnapshot(ctx, db, channel)
	if err != nil || !sameMySQLOutage(req, after) {
		return result, err
	}
	if err := verifyMySQLReplicationSource(ctx, db, channel, req.SourceUUID); err != nil {
		if errors.Is(err, errMySQLReplicationSourcePending) {
			result.SourcePending = true
			return result, nil
		}
		return result, err
	}
	latest, err := readMySQLReplicaChannel(ctx, db)
	if err != nil || !latest.exhaustedReconnects() || latest.fingerprint() != channel.fingerprint() ||
		latest.fields["Last_IO_Error_Timestamp"] != channel.fields["Last_IO_Error_Timestamp"] ||
		latest.fields["Last_IO_Error"] != channel.fields["Last_IO_Error"] {
		return result, err
	}
	err = db.MySQLReplication().StartReceiver(ctx, channel.legacy)
	result.Started = err == nil
	return result, clusterDatabaseError(err)
}

func verifyMySQLReplicationSource(ctx context.Context, db repo.ClusterDatabase, channel mysqlReplicaChannel, sourceUUID string) error {
	port, err := strconv.Atoi(channel.source("Port"))
	user := channel.source("User")
	password := db.Env(clusterReplicationPassword)
	if err != nil || port < 1 || port > 65535 || user == "" || user != db.Env(clusterReplicationUser) || password == "" {
		return buserr.New("ErrClusterPasswordSourceMismatch")
	}
	var args []string
	sslMode := "DISABLED"
	switch channel.source("SSL_Allowed") {
	case "No":
	case "Yes":
		sslMode = "REQUIRED"
		caFile, caPath := channel.source("SSL_CA_File"), channel.source("SSL_CA_Path")
		if channel.source("SSL_Verify_Server_Cert") == "Yes" {
			sslMode = "VERIFY_IDENTITY"
		} else if (caFile != "" && caFile != "NULL") || (caPath != "" && caPath != "NULL") {
			sslMode = "VERIFY_CA"
		}
		for field, flag := range map[string]string{
			"SSL_CA_File": "--ssl-ca=", "SSL_CA_Path": "--ssl-capath=", "SSL_Cert": "--ssl-cert=",
			"SSL_Key": "--ssl-key=", "SSL_Cipher": "--ssl-cipher=", "SSL_Crl": "--ssl-crl=",
			"SSL_Crlpath": "--ssl-crlpath=", "TLS_Version": "--tls-version=", "TLS_Ciphersuites": "--tls-ciphersuites=",
		} {
			if value := channel.source(field); value != "" && value != "NULL" {
				args = append(args, flag+value)
			}
		}
	default:
		return buserr.New("ErrClusterPasswordSourceMismatch")
	}
	args = append(args, "--ssl-mode="+sslMode)
	if key := channel.source("public_key_path"); key != "" {
		args = append(args, "--server-public-key-path="+key)
	} else if channel.fields["Get_Source_public_key"] == "1" || channel.fields["Get_Master_public_key"] == "1" {
		args = append(args, "--get-server-public-key")
	}
	if address := channel.source("Bind"); address != "" {
		args = append(args, "--bind-address="+address)
	}
	if namespace := channel.fields["Network_Namespace"]; namespace != "" {
		args = append(args, "--network-namespace="+namespace)
	}
	result, err := db.MySQLSourceIdentity(ctx, channel.source("Host"), port, user, password, args)
	if err != nil {
		return errMySQLReplicationSourcePending
	}
	if result != sourceUUID {
		return buserr.New("ErrClusterPasswordSourceMismatch")
	}
	return nil
}

func initializeMySQLReplicationRetries(ctx context.Context, install model.AppInstall) error {
	db, err := repo.NewClusterDatabase(install)
	if err != nil {
		return clusterDatabaseError(err)
	}
	wait, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		query, cancel := context.WithTimeout(wait, 5*time.Second)
		ready, err := configureMySQLReplicationRetries(query, db)
		cancel()
		if ready || wait.Err() != nil {
			return clusterDatabaseError(err)
		}
		select {
		case <-wait.Done():
			return clusterDatabaseError(err)
		case <-ticker.C:
		}
	}
}

func configureMySQLReplicationRetries(ctx context.Context, db repo.ClusterDatabase) (bool, error) {
	// MySQL 8.4.11 fixed zero retry counts stopping the receiver on some reconnect paths.
	query := db.MySQLReplication()
	version, err := query.Version(ctx)
	if err != nil {
		return false, err
	}
	base, _, _ := strings.Cut(version, "-")
	numbers := clusterUpgradeNumbers(constant.AppMysqlCluster, base)
	if numbers == nil || numbers[0] != 8 || numbers[1] != 4 || numbers[2] < 11 {
		return true, nil
	}
	unlock, err := lockClusterDataOperation(db.Install)
	if err != nil {
		return false, err
	}
	defer unlock()
	channel, err := readMySQLReplicaChannel(ctx, db)
	if err != nil {
		return false, err
	}
	if channel.legacy || channel.source("Retry_Count") == "0" {
		return true, nil
	}
	if channel.running("IO") != "Yes" || channel.running("SQL") != "Yes" {
		return false, buserr.WithName("ErrClusterUpgradeReplicaNotReady", db.Install.Name)
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	change, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	stopErr := query.StopReceiver(change)
	if stopErr == nil {
		var stopped mysqlReplicaChannel
		stopped, err = readMySQLReplicaChannel(change, db)
		if err == nil {
			if stopped.fingerprint() != channel.fingerprint() || stopped.running("IO") != "No" || stopped.running("SQL") != "Yes" {
				return true, buserr.WithName("ErrClusterUpgradeReplicaNotReady", db.Install.Name)
			}
			err = query.SetUnlimitedRetries(change)
		}
	}
	restart, finish := context.WithTimeout(context.WithoutCancel(ctx), 6*time.Second)
	defer finish()
	startErr := query.StartReceiver(restart, channel.legacy)
	return true, errors.Join(stopErr, err, startErr)
}
