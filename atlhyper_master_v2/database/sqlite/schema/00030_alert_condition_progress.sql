-- 告警条件的判断进度：过线 / 回到线内的计时起点、开的或并进的事件、恢复观察的起点。
-- 只存还有进度的条件，每轮判断后整体替换；Master 重启后读回来接着算

-- +goose Up
CREATE TABLE alert_condition_progress (
	condition_id TEXT PRIMARY KEY,
	cluster_id TEXT NOT NULL,
	phase TEXT NOT NULL,
	breach_since TEXT,
	clear_since TEXT,
	recovering_at TEXT,
	incident_id TEXT NOT NULL DEFAULT '',
	recurrence INTEGER NOT NULL DEFAULT 0,
	occurrences TEXT NOT NULL DEFAULT '[]',
	subject TEXT NOT NULL DEFAULT '',
	root_cause TEXT NOT NULL DEFAULT '',
	severity TEXT NOT NULL DEFAULT '',
	evaluated_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS alert_condition_progress;
