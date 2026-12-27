-- 送达记录说的是出了什么事（JSON，与事件列表同一种结构），页面按自己的语言写成标题；不是事件的、一组合成的、以前的记录为空串

-- +goose Up
ALTER TABLE notify_deliveries ADD COLUMN what TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE notify_deliveries DROP COLUMN what;
