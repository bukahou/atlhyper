-- 回答旁「引用的数据」与「你还可以」的按钮：回答结束时取的值（JSON），随最终回答存下，回看时不重新取。其余消息为空串。

-- +goose Up
ALTER TABLE ai_messages ADD COLUMN refs TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE ai_messages DROP COLUMN refs;
