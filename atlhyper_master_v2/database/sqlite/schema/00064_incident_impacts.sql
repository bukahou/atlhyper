-- 被一起事件连带、自己没开事件的对象（调用它失败的服务、5xx 的入口、探测失败的域名）：每起事件每个对象一行，
-- 记在源头（或没有归到别人下面的那一起）下；首次 / 最近、失败次数与峰值错误率按各轮取大。
-- aiops_incident_impact_checks：这起事件进行期间哪几类证据真的取到过（调用一侧的边、入口的请求统计、外部探测），
-- 没取到的那一类在页面上写「没取到」，不写成「没有被连带的」

-- +goose Up
CREATE TABLE IF NOT EXISTS aiops_incident_impacts (
	incident_id TEXT NOT NULL,
	entity_key TEXT NOT NULL,
	cluster_id TEXT NOT NULL,
	kind TEXT NOT NULL,
	via TEXT NOT NULL DEFAULT '',
	edge TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL,
	first_seen TEXT NOT NULL,
	last_seen TEXT NOT NULL,
	failed_calls INTEGER NOT NULL DEFAULT 0,
	peak_error_pct REAL,
	PRIMARY KEY (incident_id, entity_key),
	FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_aiops_incident_impacts_cluster ON aiops_incident_impacts(cluster_id, entity_key);

CREATE TABLE IF NOT EXISTS aiops_incident_impact_checks (
	incident_id TEXT NOT NULL,
	source TEXT NOT NULL,
	checked_at TEXT NOT NULL,
	PRIMARY KEY (incident_id, source),
	FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE IF EXISTS aiops_incident_impact_checks;
DROP INDEX IF EXISTS idx_aiops_incident_impacts_cluster;
DROP TABLE IF EXISTS aiops_incident_impacts;
