-- 路由映射按（集群，域名，路径，后端）唯一：Gateway API 的 HTTPRoute 一个域名可以转给几个后端（几条规则、或同一条规则按权重分给几个），
-- 路径都记作 /，原来按（集群，域名，路径）唯一只容得下一个。SQLite 改不了唯一约束，所以重建表；已有的行原样搬过去（编号不变），
-- 原来每个（域名，路径）只有一行，在新的唯一键下同样不重复。

-- +goose Up
CREATE TABLE slo_route_mapping_v2 (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	cluster_id TEXT NOT NULL,
	domain TEXT NOT NULL,
	path_prefix TEXT NOT NULL DEFAULT '/',
	ingress_name TEXT NOT NULL,
	namespace TEXT NOT NULL,
	tls INTEGER NOT NULL DEFAULT 1,
	service_key TEXT NOT NULL,
	service_name TEXT NOT NULL,
	service_port INTEGER NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(cluster_id, domain, path_prefix, service_key)
);
INSERT INTO slo_route_mapping_v2 (id, cluster_id, domain, path_prefix, ingress_name, namespace, tls, service_key, service_name, service_port, created_at, updated_at)
	SELECT id, cluster_id, domain, path_prefix, ingress_name, namespace, tls, service_key, service_name, service_port, created_at, updated_at FROM slo_route_mapping;
DROP TABLE slo_route_mapping;
ALTER TABLE slo_route_mapping_v2 RENAME TO slo_route_mapping;
CREATE INDEX idx_route_mapping_domain ON slo_route_mapping(cluster_id, domain);
CREATE INDEX idx_route_mapping_service ON slo_route_mapping(cluster_id, service_key);

-- +goose Down
-- 同一（域名，路径）的几个后端只留排序后的第一个（第 77 版的代码对 HTTPRoute 域名写的就是这一个）
CREATE TABLE slo_route_mapping_v1 (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	cluster_id TEXT NOT NULL,
	domain TEXT NOT NULL,
	path_prefix TEXT NOT NULL DEFAULT '/',
	ingress_name TEXT NOT NULL,
	namespace TEXT NOT NULL,
	tls INTEGER NOT NULL DEFAULT 1,
	service_key TEXT NOT NULL,
	service_name TEXT NOT NULL,
	service_port INTEGER NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(cluster_id, domain, path_prefix)
);
INSERT OR IGNORE INTO slo_route_mapping_v1 (id, cluster_id, domain, path_prefix, ingress_name, namespace, tls, service_key, service_name, service_port, created_at, updated_at)
	SELECT id, cluster_id, domain, path_prefix, ingress_name, namespace, tls, service_key, service_name, service_port, created_at, updated_at
	FROM slo_route_mapping ORDER BY cluster_id, domain, path_prefix, service_key;
DROP TABLE slo_route_mapping;
ALTER TABLE slo_route_mapping_v1 RENAME TO slo_route_mapping;
CREATE INDEX idx_route_mapping_domain ON slo_route_mapping(cluster_id, domain);
CREATE INDEX idx_route_mapping_service ON slo_route_mapping(cluster_id, service_key);
