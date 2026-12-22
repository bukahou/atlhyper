-- 调查给的方案，那份报告里证实了的判断有哪几条说的就是它改的对象（建方案时记下，model.PlanEvidence 的 JSON 数组）；
-- "[]" = 一条都没有。不是调查给的、升级前建的、建的时候没读到报告的为空串。

-- +goose Up
ALTER TABLE action_plans ADD COLUMN evidence_json TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE action_plans DROP COLUMN evidence_json;
