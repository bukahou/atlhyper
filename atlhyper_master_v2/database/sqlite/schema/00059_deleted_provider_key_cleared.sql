-- 已经软删除的模型服务清空 API Key（删除时起同样清空）：删掉的服务没有任何读取方，密文留在库里只多一份要保护的凭据。
-- 没有恢复已删除模型服务的入口；要再用同一个服务只能重新添加并填写 API Key

-- +goose Up
UPDATE ai_providers SET api_key = '' WHERE deleted_at IS NOT NULL AND api_key <> '';

-- +goose Down
-- 清掉的 API Key 无法恢复
SELECT 1;
