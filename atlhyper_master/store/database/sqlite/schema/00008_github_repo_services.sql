-- GitHub 仓库里的代码对应集群里的哪些服务。没有可靠的自动来源，由人在设置 · GitHub 里填。
-- 用在：错误详情里「这段代码最近的改动」、变更时间线里的提交记录。服务按命名空间 + 名称记，不分集群。

-- +goose Up
CREATE TABLE github_repo_services (
	repo       TEXT NOT NULL,
	namespace  TEXT NOT NULL,
	service    TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY (repo, namespace, service)
);

-- +goose Down
DROP TABLE IF EXISTS github_repo_services;
