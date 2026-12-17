-- 代码仓库登记与剖析带环境。
--
-- github_repo_services.environment：登记只对这个环境的服务（空串 = 只对没报环境的）；NULL = 各环境都算。
-- 已有的登记都是 NULL，读出来与加这一列之前一样。同一个仓库可以按环境登记同一个服务几次，原主键（仓库，命名空间，服务）
-- 容不下，SQLite 改不了主键，所以重建表；唯一性改由索引保证（NULL 与空串是两种登记，各占一行）。
--
-- profiles.environment：抓的是哪个环境的服务（空串 = 没报环境）；NULL = 加这一列之前抓的，不知道是哪个环境，
-- 按环境读时也列出来。

-- +goose Up
CREATE TABLE github_repo_services_v2 (
	repo        TEXT NOT NULL,
	namespace   TEXT NOT NULL,
	service     TEXT NOT NULL,
	environment TEXT,
	created_at  TEXT NOT NULL
);
INSERT INTO github_repo_services_v2 (repo, namespace, service, environment, created_at)
	SELECT repo, namespace, service, NULL, created_at FROM github_repo_services;
DROP TABLE github_repo_services;
ALTER TABLE github_repo_services_v2 RENAME TO github_repo_services;
CREATE UNIQUE INDEX ux_github_repo_services ON github_repo_services(repo, namespace, service, environment IS NULL, ifnull(environment, ''));

ALTER TABLE profiles ADD COLUMN environment TEXT;

-- +goose Down
ALTER TABLE profiles DROP COLUMN environment;

CREATE TABLE github_repo_services_v1 (
	repo       TEXT NOT NULL,
	namespace  TEXT NOT NULL,
	service    TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY (repo, namespace, service)
);
INSERT OR IGNORE INTO github_repo_services_v1 (repo, namespace, service, created_at)
	SELECT repo, namespace, service, created_at FROM github_repo_services ORDER BY environment IS NULL DESC;
DROP TABLE github_repo_services;
ALTER TABLE github_repo_services_v1 RENAME TO github_repo_services;
