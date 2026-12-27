-- 内置模型加了 Claude Sonnet 5.6、Opus 5.6（启动时由种子补上），排在各自的 5.5 前面：已有的几行让出位置。
-- 人改过次序的（不是原来那个数）不动

-- +goose Up
UPDATE ai_provider_models SET sort_order = 6 WHERE provider = 'anthropic' AND model = 'claude-fable-5-2' AND sort_order = 4;
UPDATE ai_provider_models SET sort_order = 5 WHERE provider = 'anthropic' AND model = 'claude-opus-5-5' AND sort_order = 3;
UPDATE ai_provider_models SET sort_order = 3 WHERE provider = 'anthropic' AND model = 'claude-sonnet-5-5' AND sort_order = 2;

-- +goose Down
UPDATE ai_provider_models SET sort_order = 2 WHERE provider = 'anthropic' AND model = 'claude-sonnet-5-5' AND sort_order = 3;
UPDATE ai_provider_models SET sort_order = 3 WHERE provider = 'anthropic' AND model = 'claude-opus-5-5' AND sort_order = 5;
UPDATE ai_provider_models SET sort_order = 4 WHERE provider = 'anthropic' AND model = 'claude-fable-5-2' AND sort_order = 6;
