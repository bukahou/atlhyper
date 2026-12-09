-- 每台节点上次见到的开机编号与内核版本：变了 = 节点重启过（内核变了 = 带内核升级的重启），记成一条变更。
-- 落库是为了主控自己重启（常与节点重启同时发生）后还比得出来；只记最近一次，不留历史（历史在 change_events）

-- +goose Up
CREATE TABLE node_boots (
	cluster_id     TEXT NOT NULL,
	node           TEXT NOT NULL,
	boot_id        TEXT NOT NULL DEFAULT '',
	kernel_version TEXT NOT NULL DEFAULT '',
	seen_at        TEXT NOT NULL,
	PRIMARY KEY (cluster_id, node)
);

-- +goose Down
DROP TABLE IF EXISTS node_boots;
