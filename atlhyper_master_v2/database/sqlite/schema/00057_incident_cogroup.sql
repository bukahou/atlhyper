-- 同一时刻一起出问题的事件归成一组（同一集群、同一条检测、开立时间相隔很短的几起）：每起记下它属于哪一组，
-- 组编号 = 代表那一起的事件号（代表自己也记）。只表示同时发生，不是因果上的源头（那是 aiops_incident_links）。
-- 已有的事件为空串（不在任何组里）

-- +goose Up
ALTER TABLE aiops_incidents ADD COLUMN cogroup_id TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_aiops_incidents_cogroup ON aiops_incidents(cogroup_id) WHERE cogroup_id != '';

-- +goose Down
DROP INDEX IF EXISTS idx_aiops_incidents_cogroup;
ALTER TABLE aiops_incidents DROP COLUMN cogroup_id;
