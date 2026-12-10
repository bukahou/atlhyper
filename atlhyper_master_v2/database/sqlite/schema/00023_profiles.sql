-- 按需剖析的结果（S3）：Agent 抓回的剖析文件由 Master 解析成树（gzip 的 JSON）与「占得最多的」。保留 30 天。

-- +goose Up
CREATE TABLE profiles (
	id           TEXT PRIMARY KEY,
	cluster_id   TEXT NOT NULL,
	namespace    TEXT NOT NULL,
	service      TEXT NOT NULL,
	pod          TEXT NOT NULL,
	kind         TEXT NOT NULL,
	seconds      INTEGER NOT NULL,
	requested_by TEXT NOT NULL,
	captured_at  TEXT NOT NULL,
	tree_gz      BLOB NOT NULL,
	top_json     TEXT NOT NULL,
	size_bytes   INTEGER NOT NULL
);
CREATE INDEX idx_profiles_service ON profiles(cluster_id, namespace, service, captured_at);

-- +goose Down
DROP INDEX IF EXISTS idx_profiles_service;
DROP TABLE IF EXISTS profiles;
