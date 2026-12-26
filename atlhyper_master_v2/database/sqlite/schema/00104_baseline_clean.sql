-- 事件开着时另外留着的平时（坏起之前的，坏的时候不学）与从什么时候坏起（Unix 秒）；没在出事为 NULL

-- +goose Up
ALTER TABLE aiops_baseline_states ADD COLUMN clean_ema REAL;
ALTER TABLE aiops_baseline_states ADD COLUMN clean_variance REAL;
ALTER TABLE aiops_baseline_states ADD COLUMN clean_since INTEGER;

-- +goose Down
ALTER TABLE aiops_baseline_states DROP COLUMN clean_since;
ALTER TABLE aiops_baseline_states DROP COLUMN clean_variance;
ALTER TABLE aiops_baseline_states DROP COLUMN clean_ema;
