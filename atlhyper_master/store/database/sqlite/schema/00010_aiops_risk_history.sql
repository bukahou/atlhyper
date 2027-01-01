-- 集群风险分的历史：每个集群每分钟一点（总览「风险分」的曲线）。保留 7 天，写入时顺带清理。

-- +goose Up
CREATE TABLE aiops_risk_history (
	cluster_id TEXT NOT NULL,
	at         TEXT NOT NULL,
	score      REAL NOT NULL,
	PRIMARY KEY (cluster_id, at)
);

-- +goose Down
DROP TABLE IF EXISTS aiops_risk_history;
