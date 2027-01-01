-- 仓库与部署的对应没有地方写，一直是空的，表删掉。

-- +goose Up
DROP TABLE repo_config;

-- +goose Down
CREATE TABLE repo_config (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	repo            TEXT NOT NULL UNIQUE,
	mapping_enabled INTEGER DEFAULT 0,
	created_at      TEXT NOT NULL,
	updated_at      TEXT NOT NULL
);
