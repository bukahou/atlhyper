-- AtlHyper 能做到哪一步（A2）：生成方案、白名单里的自己执行、白名单。
-- 自动还是手动调查仍由深度分析的触发方式管（manual / auto / schedule），这里不另存一份。单行表。

-- +goose Up
CREATE TABLE ai_autonomy (
	id            INTEGER PRIMARY KEY CHECK (id = 1),
	propose_plans INTEGER NOT NULL DEFAULT 0,
	auto_execute  INTEGER NOT NULL DEFAULT 0,
	allowlist     TEXT NOT NULL DEFAULT '[]',
	updated_at    TEXT NOT NULL,
	updated_by    TEXT NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE IF EXISTS ai_autonomy;
