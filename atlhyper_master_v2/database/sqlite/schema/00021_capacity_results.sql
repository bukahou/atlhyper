-- 容量（S6）的计算结果：kind = forecast（一项一行，key 如 volume:<ns>:<pvc>，结果里带着最近 30 天每天的最大值）
-- 或 rightsizing（整个集群一行，key = all）。页面只读这里；计算几小时一次。
-- 每天的最大值存在这里而不是只读 ClickHouse：ClickHouse 只留 7 天，预测要看 30 天。

-- +goose Up
CREATE TABLE capacity_results (
	cluster_id  TEXT NOT NULL,
	kind        TEXT NOT NULL,
	key         TEXT NOT NULL,
	computed_at TEXT NOT NULL,
	result_json TEXT NOT NULL,
	PRIMARY KEY (cluster_id, kind, key)
);

-- +goose Down
DROP TABLE IF EXISTS capacity_results;
