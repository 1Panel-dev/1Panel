# Optional index for website monitor cleanup

Use this only for an existing 1PWAF site database affected by [#14909](https://github.com/1Panel-dev/1Panel/issues/14909).
It targets the server name lookup only. It does not change the cleanup schedule or other lookups.

First check the indexes and query plan on a copy of the database.
Replace the example path with the existing file for one site.

```sh
db=/path/to/site_req_logs.db
sqlite3 -readonly "$db" <<'SQL'
.schema site_req_logs
EXPLAIN QUERY PLAN SELECT DISTINCT server_name_id FROM site_req_logs WHERE server_name_id IN (1);
SQL
```

Skip this if an index already starts with server_name_id or the plan already uses an indexed search.
Test on a backup first. Building the index scans the table, needs extra disk space for sorting and storage,
and blocks other writers. The index also adds ongoing write overhead.

For a live installation, schedule downtime, stop all readers and writers including OpenResty and the agent,
and take a consistent backup. From this directory, run once per affected database:

```sh
test -f "$db" && sqlite3 -bail "$db" < server-name-index.sql
```

Repeat the plan check before restarting services. Expect SEARCH using a covering index instead of SCAN.
To roll back during downtime, only if this script created the index, run:

```sh
test -f "$db" && sqlite3 -bail "$db" 'DROP INDEX idx_site_req_logs_server_name_id;'
```
