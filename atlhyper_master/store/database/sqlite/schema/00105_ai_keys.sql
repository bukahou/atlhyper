-- 模型厂商的密钥单独存：一把密钥（连同厂商与接口地址）下面可以有任意多个模型，模型记用哪一把。
-- 这里每个模型先各得一把；是同一把的在启动时解开比过之后合成一条（密文每次加密都不同，SQL 里比不出来），
-- settings 里的这一行就是「还没合过」的记号，合完删掉。
-- 已经软删除的模型不再有密钥

-- +goose Up
CREATE TABLE ai_keys (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL DEFAULT '',
	provider TEXT NOT NULL,
	base_url TEXT NOT NULL DEFAULT '',
	api_key TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	created_by INTEGER NOT NULL DEFAULT 0,
	updated_at TEXT NOT NULL,
	updated_by INTEGER NOT NULL DEFAULT 0
);

INSERT INTO ai_keys (id, provider, base_url, api_key, created_at, created_by, updated_at, updated_by)
SELECT id, provider, COALESCE(base_url, ''), api_key, created_at, COALESCE(created_by, 0), updated_at, COALESCE(updated_by, 0)
FROM ai_providers WHERE deleted_at IS NULL;

ALTER TABLE ai_providers ADD COLUMN key_id INTEGER;
UPDATE ai_providers SET key_id = id WHERE deleted_at IS NULL;
CREATE INDEX idx_ai_providers_key ON ai_providers(key_id);

ALTER TABLE ai_providers DROP COLUMN api_key;
ALTER TABLE ai_providers DROP COLUMN base_url;
ALTER TABLE ai_providers DROP COLUMN provider;

INSERT INTO settings (key, value, description, updated_at, updated_by)
SELECT 'ai_keys.merge_pending', 'true', '升级后还没把相同的模型密钥合成一条；启动时合完就删掉这一行', strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), 0
WHERE EXISTS (SELECT 1 FROM ai_keys);

-- +goose Down
ALTER TABLE ai_providers ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_providers ADD COLUMN base_url TEXT DEFAULT '';
ALTER TABLE ai_providers ADD COLUMN api_key TEXT NOT NULL DEFAULT '';
UPDATE ai_providers SET
	provider = COALESCE((SELECT provider FROM ai_keys WHERE ai_keys.id = ai_providers.key_id), ''),
	base_url = COALESCE((SELECT base_url FROM ai_keys WHERE ai_keys.id = ai_providers.key_id), ''),
	api_key = COALESCE((SELECT api_key FROM ai_keys WHERE ai_keys.id = ai_providers.key_id), '');
DROP INDEX idx_ai_providers_key;
ALTER TABLE ai_providers DROP COLUMN key_id;
DROP TABLE ai_keys;
DELETE FROM settings WHERE key = 'ai_keys.merge_pending';
