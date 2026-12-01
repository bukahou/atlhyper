-- 外部探测的配置（每个集群的每个对外域名一行）：打开哪个路径、什么算打得开、多久一次、连续失败几次算打不开。
-- 没有这一行的域名用默认值（model_v3/probe.DefaultTarget）。Agent 每分钟拉一次。

-- +goose Up
CREATE TABLE probe_targets (
	cluster_id  TEXT NOT NULL,
	host        TEXT NOT NULL,
	path        TEXT NOT NULL DEFAULT '/',
	expect      TEXT NOT NULL DEFAULT '2xx',
	interval_s  INTEGER NOT NULL DEFAULT 30,
	fail_after  INTEGER NOT NULL DEFAULT 3,
	updated_by  TEXT NOT NULL DEFAULT '',
	updated_at  TEXT NOT NULL,
	PRIMARY KEY (cluster_id, host)
);

-- +goose Down
DROP TABLE IF EXISTS probe_targets;
