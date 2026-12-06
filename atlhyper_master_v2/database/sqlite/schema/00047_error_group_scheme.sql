-- 一种错误最近一次按哪一版分法记下（apm.ErrorGroupScheme）。分组键的规则改了以后，按旧分法记下的种类不会再出现，
-- 盯着它的告警条件读到的是「读不到」而不是 0。加这一列之前记下的为 0：之后再出现时按新的版本更新

-- +goose Up
ALTER TABLE error_groups ADD COLUMN scheme INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE error_groups DROP COLUMN scheme;
