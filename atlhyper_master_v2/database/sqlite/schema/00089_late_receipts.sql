-- 晚到的与互相矛盾的执行回执。
-- command_history.conflict_result / conflict_at：与已存下的结果相反的另一份回执（结论的 JSON）与收到的时刻，两条都留、以先存下的为准。
-- action_plans.needs_verification：待核实的原因（receipt_contradicts 后来到的回执与结论相反 / conflicting_receipts 同一条指令报了相反的结果）；没有为空串。

-- +goose Up
ALTER TABLE command_history ADD COLUMN conflict_result TEXT NOT NULL DEFAULT '';
ALTER TABLE command_history ADD COLUMN conflict_at TEXT NOT NULL DEFAULT '';
ALTER TABLE action_plans ADD COLUMN needs_verification TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE action_plans DROP COLUMN needs_verification;
ALTER TABLE command_history DROP COLUMN conflict_at;
ALTER TABLE command_history DROP COLUMN conflict_result;
