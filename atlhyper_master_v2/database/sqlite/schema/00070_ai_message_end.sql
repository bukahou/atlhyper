-- 提问的最终回答为什么停（answered / output_truncated / content_filter / no_answer）与这次提问是否有别的部分没存上（提问、各轮、工具结果），
-- 随最终回答存下，刷新后照样看得到。其余消息与以前的回答为空串 / 0（读出来与以前一样，不写说明）。

-- +goose Up
ALTER TABLE ai_messages ADD COLUMN end_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_messages ADD COLUMN history_incomplete INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE ai_messages DROP COLUMN history_incomplete;
ALTER TABLE ai_messages DROP COLUMN end_reason;
