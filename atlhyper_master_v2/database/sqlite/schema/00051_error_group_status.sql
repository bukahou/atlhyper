-- 一种错误最近一次合入时最常见的 HTTP 状态码与出错那一段的方法：告警条件列表等不再查一遍链路就能写出「是哪一种」。
-- 加这两列之前记下的为 0 / 空串，之后再出现时补上

-- +goose Up
ALTER TABLE error_groups ADD COLUMN status_code INTEGER NOT NULL DEFAULT 0;
ALTER TABLE error_groups ADD COLUMN method TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE error_groups DROP COLUMN method;
ALTER TABLE error_groups DROP COLUMN status_code;
