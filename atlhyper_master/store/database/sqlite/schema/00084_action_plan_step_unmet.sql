-- 方案下结论的那一步记下哪几条成功条件没达标（或没法判）、当时读到多少：JSON 数组，
-- 一个改动关联几个服务时写得清是哪个服务。其余的步与改版前写的为空串（没记）。

-- +goose Up
ALTER TABLE action_plan_steps ADD COLUMN unmet TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE action_plan_steps DROP COLUMN unmet;
