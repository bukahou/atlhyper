-- 送达记录的标题按代码与参数存（界面按自己的语言写成句子）；旧行没有代码，界面照原文显示

-- +goose Up
ALTER TABLE notify_deliveries ADD COLUMN title_code TEXT NOT NULL DEFAULT '';
ALTER TABLE notify_deliveries ADD COLUMN title_params TEXT NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE notify_deliveries DROP COLUMN title_params;
ALTER TABLE notify_deliveries DROP COLUMN title_code;
