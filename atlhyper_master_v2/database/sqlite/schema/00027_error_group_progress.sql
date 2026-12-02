-- 错误合并「已经刷新到哪」：每个集群一行，Master 重启后接着刷，不再漏掉停机期间的错误

-- +goose Up
CREATE TABLE error_group_progress (
	cluster_id TEXT PRIMARY KEY,
	refreshed_until TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS error_group_progress;
