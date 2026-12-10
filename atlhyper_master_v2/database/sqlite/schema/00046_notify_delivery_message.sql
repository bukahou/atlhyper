-- 送达记录存下发出去的消息（标题、正文、格式）：每次发送后写到这个批次的全部记录上，随送达记录一起按保留期清掉。
-- 之前的行为空串（页面写「这条记录没有存正文」）

-- +goose Up
ALTER TABLE notify_deliveries ADD COLUMN message_subject TEXT NOT NULL DEFAULT '';
ALTER TABLE notify_deliveries ADD COLUMN message_body TEXT NOT NULL DEFAULT '';
ALTER TABLE notify_deliveries ADD COLUMN message_format TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE notify_deliveries DROP COLUMN message_format;
ALTER TABLE notify_deliveries DROP COLUMN message_body;
ALTER TABLE notify_deliveries DROP COLUMN message_subject;
