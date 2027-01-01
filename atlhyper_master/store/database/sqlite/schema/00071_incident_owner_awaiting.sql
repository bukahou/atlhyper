-- 转交后等对方接手：awaiting = 1 表示已指派给这个人、对方还没点「我来处理」；认领与接手后为 0。
-- 已有的处理人行都记 0（已接手），读出来与以前一样。

-- +goose Up
ALTER TABLE incident_owners ADD COLUMN awaiting INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE incident_owners DROP COLUMN awaiting;
