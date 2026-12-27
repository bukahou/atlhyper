-- 每个 StatefulSet / DaemonSet 上次见到的镜像：主控重启后的第一份快照与它不同 = 停机期间更新过，补记一次发布
-- （Deployment 按名下的 ReplicaSet 补，不用这张表）。只记最近一次，历史在 change_events

-- +goose Up
CREATE TABLE workload_images (
	cluster_id TEXT NOT NULL,
	entity_key TEXT NOT NULL,
	images     TEXT NOT NULL,
	seen_at    TEXT NOT NULL,
	PRIMARY KEY (cluster_id, entity_key)
);

-- +goose Down
DROP TABLE IF EXISTS workload_images;
