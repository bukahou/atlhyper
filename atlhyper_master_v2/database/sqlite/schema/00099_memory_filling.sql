-- 「内存快到上限」：事件的证据里多那几个数与内存曲线（aiops.MemoryFilling 的 JSON），别的信号与以前的记录为空串；
-- aiops_memory_trends 每个集群一行，各容器这一次启动以来的内存（JSON 再压缩），主控重启之后接着看，不用从头等几个小时

-- +goose Up
ALTER TABLE aiops_incident_signals ADD COLUMN memory TEXT NOT NULL DEFAULT '';
CREATE TABLE aiops_memory_trends (
    cluster_id TEXT PRIMARY KEY,
    trends     BLOB NOT NULL,
    saved_at   TEXT NOT NULL
);

-- +goose Down
DROP TABLE aiops_memory_trends;
ALTER TABLE aiops_incident_signals DROP COLUMN memory;
