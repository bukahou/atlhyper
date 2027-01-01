-- 告警那一句的结构化内容（哪一种事与用到的值），JSON（alert.SummaryFacts）；以前的告警为空串，照 summary 原文写。
-- 消息按后台写作语言写这一句，不从中文原文里读

-- +goose Up
ALTER TABLE alerts ADD COLUMN summary_facts TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE alerts DROP COLUMN summary_facts;
