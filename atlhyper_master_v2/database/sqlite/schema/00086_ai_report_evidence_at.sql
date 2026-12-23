-- 调查报告按几点的情况查的（evidence_at：开始取证据的时刻）；存下时事件已不是那时的样子记在 outdated：
-- recovered（查的时候恢复了）/ recurred（又开始了新的一轮），还是那时的样子为空串。
-- 改版前的两列都为空串（按报告时刻减去用时算）。

-- +goose Up
ALTER TABLE ai_reports ADD COLUMN evidence_at TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_reports ADD COLUMN outdated TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE ai_reports DROP COLUMN outdated;
ALTER TABLE ai_reports DROP COLUMN evidence_at;
