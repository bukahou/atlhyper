-- 变更记录：比对前后两份快照发现的发布、扩缩容、改配置、任务、封锁节点。
-- AtlHyper 自己下发的写指令不进这张表（指令历史就是它的来源），查询时合并。
-- detail 只记前后差别（镜像、副本数等），不记配置内容。保留 30 天。

-- +goose Up
CREATE TABLE change_events (
	id         TEXT PRIMARY KEY,
	cluster_id TEXT NOT NULL,
	at         TEXT NOT NULL,
	kind       TEXT NOT NULL,
	entity_key TEXT NOT NULL,
	detail     TEXT NOT NULL DEFAULT '{}',
	actor      TEXT NOT NULL DEFAULT '',
	source     TEXT NOT NULL
);
CREATE INDEX idx_change_events_cluster_at ON change_events(cluster_id, at);
CREATE INDEX idx_change_events_entity ON change_events(cluster_id, entity_key, at);

-- +goose Down
DROP TABLE IF EXISTS change_events;
