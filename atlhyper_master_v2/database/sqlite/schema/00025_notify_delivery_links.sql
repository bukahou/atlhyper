-- 送达记录：对应的事件编号（铃铛里点得到事件）与失败的类别（页面按类别说，不显示原文）

-- +goose Up
ALTER TABLE notify_deliveries ADD COLUMN incident_id TEXT NOT NULL DEFAULT '';
ALTER TABLE notify_deliveries ADD COLUMN error_kind TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE notify_deliveries DROP COLUMN error_kind;
ALTER TABLE notify_deliveries DROP COLUMN incident_id;
