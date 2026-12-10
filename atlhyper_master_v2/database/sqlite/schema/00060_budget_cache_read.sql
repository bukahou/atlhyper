-- 角色预算：读缓存的 token 单独记日 / 月用量，不计入输入上限、不设上限。
-- 已有行从 0 开始；之前记进输入用量的读缓存无法拆出，输入用量不动

-- +goose Up
ALTER TABLE ai_role_budget ADD COLUMN daily_cache_read_tokens_used INTEGER NOT NULL DEFAULT 0;
ALTER TABLE ai_role_budget ADD COLUMN monthly_cache_read_tokens_used INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE ai_role_budget DROP COLUMN monthly_cache_read_tokens_used;
ALTER TABLE ai_role_budget DROP COLUMN daily_cache_read_tokens_used;
