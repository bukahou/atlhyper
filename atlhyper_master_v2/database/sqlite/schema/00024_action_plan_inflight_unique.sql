-- 同一对象同时只能有一个方案在执行 / 观察 / 改回去：应用里先数再改，两人同时批准时由这里兜底

-- +goose Up
CREATE UNIQUE INDEX idx_action_plans_inflight ON action_plans(cluster_id, target_key)
	WHERE status IN ('executing', 'watching', 'rolling_back');

-- +goose Down
DROP INDEX IF EXISTS idx_action_plans_inflight;
