-- 风险状态机开的事件按「同一组副本先后出同样的事」归组的规则（命名空间 / 信号 / 原因 / 容器名，开立时按快照算出）：
-- 存下来，重启后放回时照它判断，重启前开立、还没归组的事件照样与之后开立的归成一组。
-- 检测开的事件的规则由来源列推出，不存；已有的事件为空串

-- +goose Up
ALTER TABLE aiops_incidents ADD COLUMN cogroup_rule TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE aiops_incidents DROP COLUMN cogroup_rule;
