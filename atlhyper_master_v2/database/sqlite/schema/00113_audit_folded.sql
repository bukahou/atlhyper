-- 审计里合起来记的一条代表多少次（没登录的人被拒的写操作来得太多时，超出的只计数）；0 = 就是这一次

-- +goose Up
ALTER TABLE audit_logs ADD COLUMN folded_count INTEGER NOT NULL DEFAULT 0;

-- +goose Down
DELETE FROM audit_logs WHERE folded_count > 0;
ALTER TABLE audit_logs DROP COLUMN folded_count;
