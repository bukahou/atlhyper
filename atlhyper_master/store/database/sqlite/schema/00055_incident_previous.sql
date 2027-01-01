-- 事件恢复后稳定够久又出问题时另开一起：新的一起记下它接在哪一起后面（后一起由这一列反查）。
-- 已有的事件为空串（没有前一起）

-- +goose Up
ALTER TABLE aiops_incidents ADD COLUMN previous_incident_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_aiops_incidents_previous ON aiops_incidents(previous_incident_id) WHERE previous_incident_id != '';

-- +goose Down
DROP INDEX IF EXISTS idx_aiops_incidents_previous;
ALTER TABLE aiops_incidents DROP COLUMN previous_incident_id;
