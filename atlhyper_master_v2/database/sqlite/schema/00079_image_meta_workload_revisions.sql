-- 代码来源与线上版本：镜像标注的缓存、工作负载跑过哪些镜像。
--
-- image_meta：按镜像摘要读到的 OCI 标注（source / revision）。摘要是内容寻址的，读到了（含「没有标注」）就一直有效；
-- 读失败的按 attempts 退避重读。多架构镜像的索引摘要按节点的平台（platform，如 linux/arm64）各存一行，单架构的 platform 为空串。
--
-- workload_revisions：哪个工作负载的哪个容器在什么时间段跑过哪个镜像摘要（K8s 落点，不是服务身份）。
-- 同一个摘要只有一行，之后只更新最后看到的时刻；提交号读时按 image_meta 与 image_ref 认（⛔ 不另存一份）。

-- +goose Up
CREATE TABLE image_meta (
	digest        TEXT NOT NULL,
	platform      TEXT NOT NULL DEFAULT '',
	repository    TEXT NOT NULL,
	source        TEXT NOT NULL DEFAULT '',
	revision      TEXT NOT NULL DEFAULT '',
	source_from   TEXT NOT NULL DEFAULT '',
	revision_from TEXT NOT NULL DEFAULT '',
	status        TEXT NOT NULL,
	attempts      INTEGER NOT NULL DEFAULT 0,
	fetched_at    TEXT NOT NULL,
	PRIMARY KEY (digest, platform)
);

CREATE TABLE workload_revisions (
	cluster_id    TEXT NOT NULL,
	k8s_namespace TEXT NOT NULL,
	kind          TEXT NOT NULL,
	workload      TEXT NOT NULL,
	container     TEXT NOT NULL,
	digest        TEXT NOT NULL,
	image_ref     TEXT NOT NULL,
	first_seen    TEXT NOT NULL,
	last_seen     TEXT NOT NULL,
	PRIMARY KEY (cluster_id, k8s_namespace, kind, workload, container, digest)
);
CREATE INDEX ix_workload_revisions_last_seen ON workload_revisions(last_seen);

-- +goose Down
DROP INDEX ix_workload_revisions_last_seen;
DROP TABLE workload_revisions;
DROP TABLE image_meta;
