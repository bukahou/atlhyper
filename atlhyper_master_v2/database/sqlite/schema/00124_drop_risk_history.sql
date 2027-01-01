-- 集群风险分每分钟一点的历史没有地方读，不再写，表一并删掉。

-- +goose Up
DROP TABLE aiops_risk_history;

-- +goose Down
CREATE TABLE aiops_risk_history (
	cluster_id TEXT NOT NULL,
	at         TEXT NOT NULL,
	score      REAL NOT NULL,
	PRIMARY KEY (cluster_id, at)
);
