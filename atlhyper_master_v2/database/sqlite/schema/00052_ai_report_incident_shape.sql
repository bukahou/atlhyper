-- 调查报告记下调查时事件的严重度与成员数：同一起事件复发时，严重度比上次自动调查时高、或成员比上次多，才不受自动调查的间隔与次数限制。
-- 旧报告为空串 / 0（不知道当时的样子，不算升高或变多）

-- +goose Up
ALTER TABLE ai_reports ADD COLUMN incident_severity TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_reports ADD COLUMN incident_members INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE ai_reports DROP COLUMN incident_members;
ALTER TABLE ai_reports DROP COLUMN incident_severity;
