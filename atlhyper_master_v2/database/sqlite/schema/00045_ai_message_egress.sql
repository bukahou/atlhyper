-- 对话里每次工具结果交出去之前：出口兜底换掉了几处疑似凭据（[{kind,count}] 的 JSON）、
-- 来源 AI 的查询按名单去掉了什么（{attributes,fields,rows} 的 JSON）。只计数，不含原文；原文过了保留期清掉后照留。
-- 之前的行为空串（没有计数）

-- +goose Up
ALTER TABLE ai_messages ADD COLUMN redactions TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_messages ADD COLUMN narrowed TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE ai_messages DROP COLUMN narrowed;
ALTER TABLE ai_messages DROP COLUMN redactions;
