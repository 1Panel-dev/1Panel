-- Run offline against one site_req_logs.db after reviewing README.md.
CREATE INDEX IF NOT EXISTS idx_site_req_logs_server_name_id
    ON site_req_logs(server_name_id);
