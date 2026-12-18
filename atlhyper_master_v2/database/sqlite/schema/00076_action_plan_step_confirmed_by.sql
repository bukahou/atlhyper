-- 方案下结论的那一步（达标、没达标要改回）记下改动生效是靠什么确认的：receipt = 有 Agent 的执行回执；
-- current_value = 结果没回来，只凭对象现值是方案设的值。其余的步与改版前写的为空串（没记）。

-- +goose Up
ALTER TABLE action_plan_steps ADD COLUMN confirmed_by TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE action_plan_steps DROP COLUMN confirmed_by;
