-- 方案步骤的附带内容（model.PlanStepExtra 的 JSON）：核实时人写的一句话、对象被谁在什么时候接管；没有为空串。
-- 待核实的方案按对象找（同一对象不再自动动手）用的索引一并加上；没有待核实的不进索引。

-- +goose Up
ALTER TABLE action_plan_steps ADD COLUMN detail TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_action_plans_unverified ON action_plans(cluster_id, target_key) WHERE needs_verification != '';

-- +goose Down
DROP INDEX idx_action_plans_unverified;
ALTER TABLE action_plan_steps DROP COLUMN detail;
