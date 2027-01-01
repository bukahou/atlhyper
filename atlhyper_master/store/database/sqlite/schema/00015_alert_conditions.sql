-- 告警条件（A5）：用户定的线，过了线就开立事件；事件表记下来源，状态机重启恢复时跳过条件开的事件。

-- +goose Up
CREATE TABLE alert_conditions (
	id          TEXT PRIMARY KEY,
	cluster_id  TEXT NOT NULL,
	name        TEXT NOT NULL,
	source      TEXT NOT NULL,
	target_json TEXT NOT NULL,
	metric      TEXT NOT NULL,
	op          TEXT NOT NULL,
	threshold   REAL NOT NULL,
	unit        TEXT NOT NULL,
	for_seconds INTEGER NOT NULL,
	severity    TEXT NOT NULL,
	enabled     INTEGER NOT NULL,
	created_by  TEXT NOT NULL,
	created_at  TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);
CREATE INDEX idx_alert_conditions_cluster ON alert_conditions(cluster_id);

ALTER TABLE aiops_incidents ADD COLUMN source TEXT NOT NULL DEFAULT 'detected';
ALTER TABLE aiops_incidents ADD COLUMN condition_id TEXT NOT NULL DEFAULT '';

-- +goose Down
DROP INDEX IF EXISTS idx_alert_conditions_cluster;
DROP TABLE IF EXISTS alert_conditions;
ALTER TABLE aiops_incidents DROP COLUMN condition_id;
ALTER TABLE aiops_incidents DROP COLUMN source;
