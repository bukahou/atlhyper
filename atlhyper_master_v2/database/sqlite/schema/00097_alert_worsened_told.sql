-- 归在源头下面的告警由源头那一条替它说：替它说的那条发出去的时候，它得已经坏成现在这样。
-- worsened_at = 它自己坏到现在这样（现在的严重度）的时刻；first_told_at / change_told_at = 这次持续第一次、
-- 最近一次（重复提醒不算）通知人的时刻。
-- 以前的告警为 NULL，按开始时刻（starts_at）算，与原来的做法相同

-- +goose Up
ALTER TABLE alerts ADD COLUMN worsened_at TEXT;
ALTER TABLE alerts ADD COLUMN first_told_at TEXT;
ALTER TABLE alerts ADD COLUMN change_told_at TEXT;

-- +goose Down
ALTER TABLE alerts DROP COLUMN change_told_at;
ALTER TABLE alerts DROP COLUMN first_told_at;
ALTER TABLE alerts DROP COLUMN worsened_at;
