-- 链路里的服务名 → 采集器给它标的 Deployment（Master 记下的）：Deployment 还在就一直记着，
-- 服务很久没请求、Agent 只记最近 7 天的那份已经忘了时，服务名对应规则照样认得出它的工作负载

-- +goose Up
CREATE TABLE traced_service_workloads (
	cluster_id TEXT NOT NULL,
	namespace TEXT NOT NULL,
	service TEXT NOT NULL,
	deployment TEXT NOT NULL,
	last_seen TEXT NOT NULL,
	confirmed_at TEXT NOT NULL,
	PRIMARY KEY (cluster_id, namespace, service)
);

-- +goose Down
DROP TABLE IF EXISTS traced_service_workloads;
