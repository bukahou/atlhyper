-- 第 66 号迁移只给 error_groups 加了 environment、legacy_fingerprint 两列（文件名里的 traced_workloads 字样是起名时的打算，
-- 链路服务与工作负载的对应在这里改）。
--
-- traced_service_workloads 按（命名空间，服务名，环境）分：同名服务在两个环境里各一行，各记自己 Deployment 所在的
-- K8s 命名空间（k8s_namespace；空串 = 按服务的命名空间认，与加这一列之前一样）。主键加了环境，SQLite 改不了主键，所以重建表；
-- 已有的行环境与 K8s 命名空间为空串，读出来与以前一样。
--
-- known_service_envs：主控见过的服务（命名空间，服务名）在某个 K8s 落点上最近一次的环境（同一个落点只留最近一次）。
-- 闲下来的服务按它认环境、实体键不随有没有请求来回变；主控重启后从这里读回，7 天没见过的删掉。

-- +goose Up
CREATE TABLE traced_service_workloads_v2 (
	cluster_id TEXT NOT NULL,
	namespace TEXT NOT NULL,
	service TEXT NOT NULL,
	environment TEXT NOT NULL DEFAULT '',
	k8s_namespace TEXT NOT NULL DEFAULT '',
	deployment TEXT NOT NULL,
	last_seen TEXT NOT NULL,
	confirmed_at TEXT NOT NULL,
	PRIMARY KEY (cluster_id, namespace, service, environment)
);
INSERT INTO traced_service_workloads_v2 (cluster_id, namespace, service, environment, k8s_namespace, deployment, last_seen, confirmed_at)
	SELECT cluster_id, namespace, service, '', '', deployment, last_seen, confirmed_at FROM traced_service_workloads;
DROP TABLE traced_service_workloads;
ALTER TABLE traced_service_workloads_v2 RENAME TO traced_service_workloads;

CREATE TABLE known_service_envs (
	cluster_id TEXT NOT NULL,
	namespace TEXT NOT NULL,
	service TEXT NOT NULL,
	k8s_namespace TEXT NOT NULL,
	environment TEXT NOT NULL,
	last_seen TEXT NOT NULL,
	PRIMARY KEY (cluster_id, namespace, service, k8s_namespace)
);

-- +goose Down
DROP TABLE IF EXISTS known_service_envs;
CREATE TABLE traced_service_workloads_v1 (
	cluster_id TEXT NOT NULL,
	namespace TEXT NOT NULL,
	service TEXT NOT NULL,
	deployment TEXT NOT NULL,
	last_seen TEXT NOT NULL,
	confirmed_at TEXT NOT NULL,
	PRIMARY KEY (cluster_id, namespace, service)
);
INSERT OR IGNORE INTO traced_service_workloads_v1 (cluster_id, namespace, service, deployment, last_seen, confirmed_at)
	SELECT cluster_id, namespace, service, deployment, last_seen, confirmed_at FROM traced_service_workloads
	ORDER BY environment = '' DESC, last_seen DESC;
DROP TABLE traced_service_workloads;
ALTER TABLE traced_service_workloads_v1 RENAME TO traced_service_workloads;
