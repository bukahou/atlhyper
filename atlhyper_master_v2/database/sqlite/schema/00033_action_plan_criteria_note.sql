-- 方案记下条件的说明：事件里有延迟 / 错误率的信号，但这次没加服务指标条件的原因（baseline_cold / no_service）；没有为空串

-- +goose Up
ALTER TABLE action_plans ADD COLUMN criteria_note TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE action_plans DROP COLUMN criteria_note;
