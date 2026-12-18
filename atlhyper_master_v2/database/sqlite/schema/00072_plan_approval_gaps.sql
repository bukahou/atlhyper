-- 方案批准那一刻缺的几项（自动执行要的几项，JSON 数组；空数组 = 都齐）。还没批准的与改版前批准的为空串（读出来为 null，不当成都齐）。
-- 审计里批准方案的那一条同样记下（plan_gaps，空串 = 没记）。

-- +goose Up
ALTER TABLE action_plans ADD COLUMN approval_gaps TEXT NOT NULL DEFAULT '';
ALTER TABLE audit_logs ADD COLUMN plan_gaps TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE audit_logs DROP COLUMN plan_gaps;
ALTER TABLE action_plans DROP COLUMN approval_gaps;
