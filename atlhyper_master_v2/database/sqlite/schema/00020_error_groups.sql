-- 错误合并（S4）：同一种错误（服务 + 错误类型 + 出错的操作，指纹取 sha256 的前 16 位）与它出现的每一回。
-- 一回 = 一段连续出现的时间，之后连续 24 小时没有就结束；页面上的次数与曲线按需经 Agent 查，这里只记第一次 / 最近一次与每一回。
-- 保留期：最近一次早于 90 天的种类与结束早于 90 天的回合由清理删除。

-- +goose Up
CREATE TABLE error_groups (
	cluster_id  TEXT NOT NULL,
	fingerprint TEXT NOT NULL,
	service     TEXT NOT NULL,
	namespace   TEXT NOT NULL,
	error_type  TEXT NOT NULL,
	operation   TEXT NOT NULL,
	first_seen  TEXT NOT NULL,
	last_seen   TEXT NOT NULL,
	known_by    TEXT NOT NULL DEFAULT '',
	known_at    TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (cluster_id, fingerprint)
);

CREATE TABLE error_group_episodes (
	cluster_id  TEXT NOT NULL,
	fingerprint TEXT NOT NULL,
	started_at  TEXT NOT NULL,
	ended_at    TEXT NOT NULL DEFAULT '',
	count       INTEGER NOT NULL,
	incident_id TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (cluster_id, fingerprint, started_at)
);

CREATE INDEX idx_error_group_episodes_open ON error_group_episodes(cluster_id, ended_at);

-- +goose Down
DROP INDEX IF EXISTS idx_error_group_episodes_open;
DROP TABLE IF EXISTS error_group_episodes;
DROP TABLE IF EXISTS error_groups;
