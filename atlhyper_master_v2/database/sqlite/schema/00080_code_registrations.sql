-- 代码来源的人工登记改为以服务为中心：一个（服务命名空间，服务名，环境）只对一个仓库，可带仓库里的子目录。
--
-- 从 github_repo_services（以仓库为中心，一个服务可以对几个仓库）搬过来：同一个（服务，环境）登记了几个仓库时留最早登记的那条
-- （之前代码改动按「第一个」用，留最早的与之一致）；搬完删旧表。Down 搬回（子目录丢掉；Up 时没留下的那几条回不来）。
-- environment：NULL = 各环境都算；'' = 只对没报环境的；其余 = 那个环境（与旧表同一种写法）。

-- +goose Up
CREATE TABLE code_registrations (
	namespace   TEXT NOT NULL,
	service     TEXT NOT NULL,
	environment TEXT,
	repo        TEXT NOT NULL,
	subdir      TEXT NOT NULL DEFAULT '',
	created_at  TEXT NOT NULL,
	updated_at  TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_code_registrations ON code_registrations(namespace, service, environment IS NULL, ifnull(environment, ''));

INSERT INTO code_registrations (namespace, service, environment, repo, subdir, created_at, updated_at)
	SELECT namespace, service, environment, repo, '', created_at, created_at FROM (
		SELECT namespace, service, environment, repo, created_at,
		       row_number() OVER (PARTITION BY namespace, service, environment IS NULL, ifnull(environment, '') ORDER BY created_at, rowid) AS n
		FROM github_repo_services
	) WHERE n = 1;
DROP TABLE github_repo_services;

-- +goose Down
CREATE TABLE github_repo_services (
	repo        TEXT NOT NULL,
	namespace   TEXT NOT NULL,
	service     TEXT NOT NULL,
	environment TEXT,
	created_at  TEXT NOT NULL
);
CREATE UNIQUE INDEX ux_github_repo_services ON github_repo_services(repo, namespace, service, environment IS NULL, ifnull(environment, ''));
INSERT INTO github_repo_services (repo, namespace, service, environment, created_at)
	SELECT repo, namespace, service, environment, created_at FROM code_registrations;
DROP TABLE code_registrations;
