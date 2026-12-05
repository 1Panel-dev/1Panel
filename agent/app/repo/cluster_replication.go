package repo

import (
	"context"
	"strconv"
	"strings"
)

// MySQLReplicationQuery executes replication queries against a cluster instance.
type MySQLReplicationQuery func(context.Context, string) (string, error)

type MySQLReplicaObservation struct {
	UUID       string
	ReadOnly   bool
	ObservedAt int64
	ErrorAt    int64
}

func (query MySQLReplicationQuery) PrimaryIdentity(ctx context.Context) (string, bool) {
	value, err := query(ctx, "SELECT @@server_uuid, @@read_only, @@super_read_only, @@log_bin")
	fields := strings.Fields(value)
	if err != nil || len(fields) != 4 || fields[1] != "0" || fields[2] != "0" || fields[3] != "1" {
		return "", false
	}
	return fields[0], true
}

func (query MySQLReplicationQuery) ServerIdentity(ctx context.Context) (string, error) {
	return query(ctx, "SELECT @@server_uuid")
}

func (query MySQLReplicationQuery) Version(ctx context.Context) (string, error) {
	return query(ctx, "SELECT VERSION()")
}

func (query MySQLReplicationQuery) ObserveReplica(ctx context.Context) (MySQLReplicaObservation, bool) {
	value, err := query(ctx, "SELECT @@server_uuid, @@read_only OR @@super_read_only, CAST(UNIX_TIMESTAMP(NOW(6))*1000000 AS UNSIGNED), "+
		"COALESCE(CAST(UNIX_TIMESTAMP(LAST_ERROR_TIMESTAMP)*1000000 AS UNSIGNED), 0) "+
		"FROM performance_schema.replication_connection_status WHERE CHANNEL_NAME = ''")
	fields := strings.Fields(value)
	if err != nil || len(fields) != 4 {
		return MySQLReplicaObservation{}, false
	}
	observedAt, observedErr := strconv.ParseInt(fields[2], 10, 64)
	errorAt, timeErr := strconv.ParseInt(fields[3], 10, 64)
	if observedErr != nil || timeErr != nil || observedAt <= 0 || errorAt < 0 || errorAt > observedAt {
		return MySQLReplicaObservation{}, false
	}
	return MySQLReplicaObservation{UUID: fields[0], ReadOnly: fields[1] == "1", ObservedAt: observedAt, ErrorAt: errorAt}, true
}

func (query MySQLReplicationQuery) Status(ctx context.Context, template string) (string, bool, error) {
	if !strings.HasPrefix(template, "5.7") {
		status, err := query(ctx, mysqlReplicaStatusStatement(false))
		if err == nil || !strings.HasPrefix(template, "8.0-") && !strings.HasPrefix(template, "8.0.") {
			return status, false, err
		}
	}
	status, err := query(ctx, mysqlReplicaStatusStatement(true))
	return status, true, err
}

func (query MySQLReplicationQuery) VerticalStatus(ctx context.Context, legacy bool) (string, error) {
	return query(ctx, mysqlReplicaStatusStatement(legacy)+"\\G")
}

func mysqlReplicaStatusStatement(legacy bool) string {
	if legacy {
		return "SHOW SLAVE STATUS"
	}
	return "SHOW REPLICA STATUS"
}

func (query MySQLReplicationQuery) StartReceiver(ctx context.Context, legacy bool) error {
	statement := "START REPLICA IO_THREAD FOR CHANNEL ''"
	if legacy {
		statement = "START SLAVE IO_THREAD FOR CHANNEL ''"
	}
	_, err := query(ctx, statement)
	return err
}

func (query MySQLReplicationQuery) StopReceiver(ctx context.Context) error {
	_, err := query(ctx, "STOP REPLICA IO_THREAD FOR CHANNEL ''")
	return err
}

func (query MySQLReplicationQuery) SetUnlimitedRetries(ctx context.Context) error {
	_, err := query(ctx, "CHANGE REPLICATION SOURCE TO SOURCE_RETRY_COUNT = 0 FOR CHANNEL ''")
	return err
}

func ReadPostgresReplicationStatus(ctx context.Context, query func(context.Context, string) (string, error)) (string, error) {
	return query(ctx, "SELECT json_build_object('inRecovery', pg_is_in_recovery(), 'receiver', "+
		"(SELECT to_jsonb(w) - 'conninfo' FROM pg_stat_wal_receiver w LIMIT 1));")
}
