-- 一起事件在警告 / 事件中期间，成员（Pod、节点、工作负载及其 ReplicaSet）的 K8s 事件（Normal 与 Warning）：
-- K8s 只保留约 1 小时，过期后快照里就没有了，事后看故障链证据、写调查与复盘时读这里。
-- 按（对象、原因、文字）去重；首次 / 最近 / 次数取 K8s 事件自己记的（同一条在连续几轮里都在时不累加）；文字截到 1 KB，
-- message_hash 是截断前全文的哈希（截断后相同、全文不同的两条分开记）。每起的行数上限在代码里（aiops.IncidentK8sEventsMax）

-- +goose Up
CREATE TABLE IF NOT EXISTS aiops_incident_k8s_events (
	incident_id TEXT NOT NULL,
	involved_kind TEXT NOT NULL,
	namespace TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	type TEXT NOT NULL DEFAULT '',
	reason TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	message_hash TEXT NOT NULL,
	first_at TEXT NOT NULL,
	last_at TEXT NOT NULL,
	count INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (incident_id, involved_kind, namespace, name, reason, message_hash),
	FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE
);

-- +goose Down
DROP TABLE IF EXISTS aiops_incident_k8s_events;
