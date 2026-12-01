-- 说明类消息：事件处理过程中人或 AtlHyper 做了什么（认领、转交、放手、方案的结果）。
-- 发一次就完，没有持续与结束，不进告警表；送达记录的指纹写 notice:<id>，重试与重启后接着发时从这里取内容。

-- +goose Up
CREATE TABLE notify_notices (
	id          TEXT PRIMARY KEY,
	kind        TEXT NOT NULL,
	cluster_id  TEXT NOT NULL,
	incident_id TEXT NOT NULL,
	severity    TEXT NOT NULL,
	subject     TEXT NOT NULL DEFAULT '',
	title       TEXT NOT NULL DEFAULT '',
	details     TEXT NOT NULL DEFAULT '{}',
	created_at  TEXT NOT NULL
);
CREATE INDEX idx_notify_notices_created ON notify_notices (created_at);

-- +goose Down
DROP TABLE IF EXISTS notify_notices;
