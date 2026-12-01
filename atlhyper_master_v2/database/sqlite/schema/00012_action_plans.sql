-- 方案（A1）：一个具体改动的批准、执行、观察与改回去。每一步另记一行（谁、什么时候、对应哪条指令）。

-- +goose Up
CREATE TABLE action_plans (
	id            TEXT PRIMARY KEY,
	cluster_id    TEXT NOT NULL,
	incident_id   TEXT NOT NULL DEFAULT '',
	source        TEXT NOT NULL,
	report_id     INTEGER NOT NULL DEFAULT 0,
	title         TEXT NOT NULL,
	rationale     TEXT NOT NULL DEFAULT '',
	change_json   TEXT NOT NULL,
	before_json   TEXT NOT NULL DEFAULT '',
	criteria_json TEXT NOT NULL DEFAULT '[]',
	watch_seconds INTEGER NOT NULL,
	reversible    INTEGER NOT NULL,
	status        TEXT NOT NULL,
	target_key    TEXT NOT NULL,
	created_at    TEXT NOT NULL,
	updated_at    TEXT NOT NULL,
	approved_by   TEXT NOT NULL DEFAULT '',
	approved_at   TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_action_plans_incident ON action_plans(cluster_id, incident_id);
CREATE INDEX idx_action_plans_target ON action_plans(cluster_id, target_key, status);

CREATE TABLE action_plan_steps (
	plan_id    TEXT NOT NULL,
	seq        INTEGER NOT NULL,
	at         TEXT NOT NULL,
	status     TEXT NOT NULL,
	actor      TEXT NOT NULL,
	command_id TEXT NOT NULL DEFAULT '',
	code       TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (plan_id, seq)
);

-- +goose Down
DROP TABLE IF EXISTS action_plan_steps;
DROP TABLE IF EXISTS action_plans;
