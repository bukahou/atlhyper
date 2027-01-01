-- 事件分析的结构化结论：模型调用 submit_report 交的报告。
-- findings = 根因、证实了 / 排除了 / 还不确定（JSON 对象）；proposals = 下一步的改动（JSON 数组）。旧报告为空（前端按文字报告显示）。

-- +goose Up
ALTER TABLE ai_reports ADD COLUMN findings TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_reports ADD COLUMN proposals TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE ai_reports DROP COLUMN proposals;
ALTER TABLE ai_reports DROP COLUMN findings;
