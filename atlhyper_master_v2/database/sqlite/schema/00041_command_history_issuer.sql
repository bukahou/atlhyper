-- 指令历史记下下发者（随指令给 Agent 的同一串：user:<id>、chat:conv:<对话>:user:<id>、analysis:incident:<事件>:system、
-- mcp:token:<令牌>:service_account:<id> 等）；之前的行为空串

-- +goose Up
ALTER TABLE command_history ADD COLUMN issuer TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE command_history DROP COLUMN issuer;
