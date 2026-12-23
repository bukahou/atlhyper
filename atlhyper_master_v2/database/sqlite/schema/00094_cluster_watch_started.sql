-- 从什么时候开始看一个集群：第一次收到它的快照的时刻，记一次，之后不变。
-- 装之前那段没有在看，不能说成「没有变更」「没有事件」；记录只留几十天，光看最早一条记录分不清是没在看还是没有。

-- +goose Up
CREATE TABLE cluster_watch_started (
	cluster_id TEXT NOT NULL PRIMARY KEY,
	started_at TEXT NOT NULL
);

-- 已经在看的集群：登记的时刻与最早一条变更记录，取早的
INSERT INTO cluster_watch_started (cluster_id, started_at)
SELECT cluster_id, MIN(at) FROM (
	SELECT cluster_id, created_at AS at FROM clusters
	UNION ALL
	SELECT cluster_id, at FROM change_events
) WHERE at IS NOT NULL AND at <> '' GROUP BY cluster_id;

-- +goose Down
DROP TABLE IF EXISTS cluster_watch_started;
