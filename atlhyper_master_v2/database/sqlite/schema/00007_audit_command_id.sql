-- 审计记录关联到它下发的指令：审计页展开一行时按编号取执行结果。
-- 已有的记录没有编号（空串），展开时显示「没有执行记录」。

-- +goose Up
ALTER TABLE audit_logs ADD COLUMN command_id TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE audit_logs DROP COLUMN command_id;
