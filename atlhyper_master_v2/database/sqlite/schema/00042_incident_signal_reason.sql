-- 事件证据记下信号单独给的原因码（如 Job 失败的 BackoffLimitExceeded）；之前的行为空串，读的一方按原文退回

-- +goose Up
ALTER TABLE aiops_incident_signals ADD COLUMN reason TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE aiops_incident_signals DROP COLUMN reason;
