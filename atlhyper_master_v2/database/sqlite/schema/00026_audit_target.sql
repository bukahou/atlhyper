-- 审计「对象」：这次操作的对象（JSON：kind / namespace / name），列表的「对象」一列；旧行为空串

-- +goose Up
ALTER TABLE audit_logs ADD COLUMN target TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE audit_logs DROP COLUMN target;
