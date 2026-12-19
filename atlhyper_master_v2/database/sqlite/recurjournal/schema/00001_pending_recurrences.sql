-- 排进事件写入队列、还没确认写进主库的复发：复发入队时记一行，主库写成（或放弃）后删掉；
-- 停机时剩下的，下次启动在恢复进行中的事件之前补写进主库。事件号 + 复发时刻（UTC RFC 3339，秒）是幂等键。

-- +goose Up
CREATE TABLE pending_recurrences (
    incident_id  TEXT NOT NULL,
    recurred_at  TEXT NOT NULL,
    state        TEXT NOT NULL,
    event_type   TEXT NOT NULL,
    entity_key   TEXT NOT NULL DEFAULT '',
    detail       TEXT NOT NULL DEFAULT '',
    journaled_at TEXT NOT NULL,
    PRIMARY KEY (incident_id, recurred_at)
);

-- +goose Down
DROP TABLE pending_recurrences;
