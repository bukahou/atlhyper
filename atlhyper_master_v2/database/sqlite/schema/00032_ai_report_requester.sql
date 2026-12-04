-- 深度分析报告记下谁发起的、带了什么说明（事件页「补充说明后重新调查」）；自动触发与旧报告为空串

-- +goose Up
ALTER TABLE ai_reports ADD COLUMN requested_by TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_reports ADD COLUMN note TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE ai_reports DROP COLUMN note;
ALTER TABLE ai_reports DROP COLUMN requested_by;
