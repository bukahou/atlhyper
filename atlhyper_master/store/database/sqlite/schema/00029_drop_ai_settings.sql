-- ai_settings 只存过工具超时；工具超时只认配置 MASTER_AI_TOOL_TIMEOUT，这张表没有读写方了

-- +goose Up
DROP TABLE IF EXISTS ai_settings;

-- +goose Down
CREATE TABLE IF NOT EXISTS ai_settings (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	tool_timeout INTEGER DEFAULT 30,
	updated_at TEXT NOT NULL,
	updated_by INTEGER
);
