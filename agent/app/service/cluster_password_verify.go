package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/repo"
	"github.com/1Panel-dev/1Panel/agent/buserr"
	"github.com/1Panel-dev/1Panel/agent/constant"
	"github.com/google/uuid"
)

func loadClusterPasswordMember(ctx context.Context, db repo.ClusterDatabase, req ClusterPasswordMemberRequest, saved string) (string, ClusterPasswordMemberResponse, error) {
	repair := req.CurrentPassword == req.NewPassword
	healthy := req.Action == "check" && !repair
	password := saved
	if req.Role == "master" && req.CurrentPassword != "" {
		password = req.CurrentPassword
	}
	if req.Role == "master" && req.Action == "sync" {
		password = req.NewPassword
	}
	if req.Role == "slave" && req.App != constant.AppRedisCluster && req.Action == "sync" {
		result, err := waitClusterPasswordMember(ctx, db, req, req.NewPassword)
		if err == nil {
			err = verifyClusterPasswordAuthentication(ctx, db)
		}
		return req.NewPassword, result, err
	}
	if req.Role == "master" && req.Action == "rotate" {
		if result, err := probeClusterPasswordMember(ctx, db, req, req.NewPassword, healthy, false); err == nil {
			password = req.NewPassword
			return password, result, verifyClusterPasswordAuthentication(ctx, db)
		}
	}
	verifyRedisSource := req.Role == "slave" && req.App == constant.AppRedisCluster
	result, err := probeClusterPasswordMember(ctx, db, req, password, healthy, verifyRedisSource)
	if err != nil && repair && req.Role == "slave" && req.App != constant.AppRedisCluster {
		password = req.NewPassword
		result, err = probeClusterPasswordMember(ctx, db, req, password, healthy, false)
	}
	if err != nil {
		return "", result, err
	}
	return password, result, verifyClusterPasswordAuthentication(ctx, db)
}

func verifyClusterPasswordAuthentication(ctx context.Context, db repo.ClusterDatabase) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if accepted, err := db.Probe(ctx, uuid.NewString()); err == nil && accepted {
		return buserr.New("ErrClusterPasswordAuthenticationNotEnforced")
	}
	return ctx.Err()
}

func waitClusterPasswordMember(ctx context.Context, db repo.ClusterDatabase, req ClusterPasswordMemberRequest, password string) (ClusterPasswordMemberResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		result, err := probeClusterPasswordMember(ctx, db, req, password, true, false)
		if err == nil {
			return result, nil
		}
		select {
		case <-ctx.Done():
			return result, err
		case <-ticker.C:
		}
	}
}

func probeClusterPasswordMember(ctx context.Context, db repo.ClusterDatabase, req ClusterPasswordMemberRequest, password string, healthy, verifyRedisSource bool) (ClusterPasswordMemberResponse, error) {
	var result ClusterPasswordMemberResponse
	if !validClusterPassword(password) {
		return result, buserr.New("ErrClusterPasswordAuthentication")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var err error
	switch req.App {
	case constant.AppMysqlCluster:
		result, err = probeMySQLClusterPassword(ctx, db, req, password, healthy)
	case constant.AppPostgresqlCluster:
		result, err = probePostgresClusterPassword(ctx, db, req, password, healthy)
	case constant.AppRedisCluster:
		result, err = probeRedisClusterPassword(ctx, db, req, password, healthy, verifyRedisSource)
	}
	if err != nil {
		return result, err
	}
	if result.Identity == "" || req.SourceID != "" && result.Identity != req.SourceID {
		return result, buserr.New("ErrClusterPasswordSourceMismatch")
	}
	return result, nil
}

func probeMySQLClusterPassword(ctx context.Context, db repo.ClusterDatabase, req ClusterPasswordMemberRequest, password string, healthy bool) (ClusterPasswordMemberResponse, error) {
	var result ClusterPasswordMemberResponse
	hosts, err := db.MySQLRootHosts(ctx, password)
	if err != nil {
		return result, buserr.New("ErrClusterPasswordAuthentication")
	}
	result.RootHosts = hosts
	if len(result.RootHosts) == 0 {
		return result, buserr.New("ErrClusterPasswordMySQLAccounts")
	}
	if req.Role == "master" {
		status, err := db.MySQLPasswordState(ctx, password)
		if err != nil {
			return result, buserr.New("ErrClusterPasswordAuthentication")
		}
		fields := strings.Fields(status)
		if len(fields) != 5 || fields[1] != "0" || fields[2] != "0" || fields[3] != "1" || fields[4] != "1" {
			return result, buserr.New("ErrClusterPasswordMySQLNotWritable")
		}
		result.Identity = fields[0]
		return result, nil
	}
	status, legacy, err := db.MySQLReplicaStatus(ctx, req.Template, password)
	if err != nil || strings.Count(status, ". row ") != 1 {
		return result, buserr.New("ErrClusterPasswordSourceMismatch")
	}
	fields := repo.ParseClusterStatusFields(status)
	identity, ioState, sqlState := fields["Source_UUID"], fields["Replica_IO_Running"], fields["Replica_SQL_Running"]
	if legacy {
		identity, ioState, sqlState = fields["Master_UUID"], fields["Slave_IO_Running"], fields["Slave_SQL_Running"]
	}
	if healthy && (ioState != "Yes" || sqlState != "Yes") {
		return result, buserr.New("ErrClusterPasswordReplicationUnhealthy")
	}
	result.Identity = identity
	return result, nil
}

func probePostgresClusterPassword(ctx context.Context, db repo.ClusterDatabase, req ClusterPasswordMemberRequest, password string, healthy bool) (ClusterPasswordMemberResponse, error) {
	var result ClusterPasswordMemberResponse
	status, err := db.PostgresReplicationState(ctx, password)
	if err != nil {
		return result, buserr.New("ErrClusterPasswordAuthentication")
	}
	fields := strings.Split(status, "|")
	if len(fields) != 3 || (fields[1] == "t") != (req.Role == "slave") {
		return result, buserr.New("ErrClusterPasswordSourceMismatch")
	}
	if req.Role == "slave" && healthy && fields[2] != "t" {
		return result, buserr.New("ErrClusterPasswordReplicationUnhealthy")
	}
	result.Identity = fields[0]
	return result, nil
}

func probeRedisClusterPassword(ctx context.Context, db repo.ClusterDatabase, req ClusterPasswordMemberRequest, password string, healthy, verifySource bool) (ClusterPasswordMemberResponse, error) {
	var result ClusterPasswordMemberResponse
	if req.Role == "master" {
		if ready, err := db.PingRedis(ctx, password); err != nil || !ready {
			return result, buserr.New("ErrClusterPasswordAuthentication")
		}
	}
	fields, err := db.RedisInfo(ctx, password, "replication")
	if err != nil || fields["role"] == "" {
		return result, buserr.New("ErrClusterPasswordAuthentication")
	}
	if fields["role"] != req.Role {
		return result, buserr.New("ErrClusterPasswordSourceMismatch")
	}
	if req.Role == "slave" {
		host, port := fields["master_host"], fields["master_port"]
		if host == "" || host != db.Env("MASTER_HOST") || port != db.Env("MASTER_PORT") {
			return result, buserr.New("ErrClusterPasswordSourceMismatch")
		}
		if healthy && (fields["master_link_status"] != "up" || fields["master_sync_in_progress"] != "0") {
			return result, buserr.New("ErrClusterPasswordReplicationUnhealthy")
		}
		if verifySource {
			sourcePassword := req.NewPassword
			if healthy {
				if fields["master_replid"] != req.SourceID {
					return result, buserr.New("ErrClusterPasswordSourceMismatch")
				}
				sourcePassword = db.Env(clusterSourcePassword)
			}
			identity, err := probeRedisClusterPasswordSource(ctx, db, host, port, sourcePassword)
			if err != nil {
				return result, err
			}
			result.Identity = identity
			return result, nil
		}
	}
	result.Identity = fields["master_replid"]
	return result, nil
}

func probeRedisClusterPasswordSource(ctx context.Context, db repo.ClusterDatabase, host, port, password string) (string, error) {
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 || strings.HasPrefix(host, "-") {
		return "", buserr.New("ErrClusterPasswordSourceMismatch")
	}
	if !validClusterPassword(password) {
		return "", buserr.New("ErrClusterPasswordReplicaSourceAuthentication")
	}
	source, err := db.RedisSourceInfo(ctx, host, port, password)
	if errors.Is(err, repo.ErrClusterRedisSourceAuthentication) {
		return "", buserr.New("ErrClusterPasswordReplicaSourceAuthentication")
	}
	if err != nil {
		return "", buserr.WithErr("ErrClusterPasswordReplicaSourceUnavailable", err)
	}
	if source["role"] != "master" || source["master_replid"] == "" {
		return "", buserr.New("ErrClusterPasswordSourceMismatch")
	}
	return source["master_replid"], nil
}

func rotateClusterSQLPassword(ctx context.Context, db repo.ClusterDatabase, req ClusterPasswordMemberRequest, password string, hosts []string) error {
	if req.App == constant.AppPostgresqlCluster {
		if err := db.ChangePostgresPassword(ctx, password, "", req.NewPassword); err != nil {
			return clusterPasswordCommandError(ctx)
		}
		return nil
	}
	accounts, err := db.MySQLRootAccounts(ctx, password)
	if err != nil || len(hosts) == 0 || len(accounts) != len(hosts) {
		return buserr.New("ErrClusterPasswordMySQLAccounts")
	}
	for i, account := range accounts {
		if account.Host != hosts[i] {
			return buserr.New("ErrClusterPasswordMySQLAccounts")
		}
	}
	if err := db.ChangeMySQLRootPassword(ctx, password, req.NewPassword, accounts); err != nil {
		return clusterPasswordCommandError(ctx)
	}
	return nil
}

func clusterPasswordCommandError(ctx context.Context) error {
	if ctx.Err() != nil {
		return buserr.New("ErrClusterPasswordUnconfirmed")
	}
	return buserr.New("ErrClusterPasswordApply")
}
