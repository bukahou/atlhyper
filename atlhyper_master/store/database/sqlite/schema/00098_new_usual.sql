-- 「持续变差」的事件一直没回来，人认作了新的平时：每个服务的每一项一行。主控重启后按它接着判，撤回、作废后留着当记录。
-- numbers 是认的那一刻的几个数（现在、平时、从什么时候起变差）；accepted_ms_p99 只有延迟用；
-- end_reason 空串 = 还算数，returned / expired / undone 见 aiops.NewUsual*

-- +goose Up
CREATE TABLE new_usuals (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    cluster_id      TEXT NOT NULL,
    service_key     TEXT NOT NULL,
    entity_key      TEXT NOT NULL,
    metric          TEXT NOT NULL,
    incident_id     TEXT NOT NULL,
    numbers         TEXT NOT NULL,
    accepted_ms_p99 REAL NOT NULL DEFAULT 0,
    accepted_by     TEXT NOT NULL,
    accepted_at     TEXT NOT NULL,
    ended_at        TEXT,
    end_reason      TEXT NOT NULL DEFAULT '',
    ended_by        TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_new_usuals_incident ON new_usuals (incident_id);
CREATE INDEX idx_new_usuals_accepted ON new_usuals (accepted_at);

-- +goose Down
DROP TABLE new_usuals;
