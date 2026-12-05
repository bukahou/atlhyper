-- 变更记下来源（谁做的）与认出的 AtlHyper 指令；审计记下设置改在哪个集群（变更时间线按集群列设置的修改）

-- +goose Up
ALTER TABLE change_events ADD COLUMN origin TEXT NOT NULL DEFAULT '';
ALTER TABLE change_events ADD COLUMN command_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_change_events_command ON change_events(cluster_id, command_id);

ALTER TABLE audit_logs ADD COLUMN cluster_id TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_audit_resource ON audit_logs(resource, timestamp DESC);
-- 已有的设置修改：集群在请求体里（探测配置、SLO 目标、告警条件的新建与修改）
UPDATE audit_logs SET cluster_id = json_extract(request_body, '$.clusterId')
WHERE resource IN ('probe_target', 'slo_target', 'alert_condition')
  AND CASE WHEN json_valid(request_body) THEN json_type(request_body, '$.clusterId') END = 'text';
-- 告警条件的删除没有请求体：按条件编号找同一条件更早的记录
UPDATE audit_logs SET cluster_id = COALESCE((
    SELECT b.cluster_id FROM audit_logs b
    WHERE b.resource = 'alert_condition' AND b.cluster_id != ''
      AND CASE WHEN json_valid(b.target) THEN json_extract(b.target, '$.name') END = json_extract(audit_logs.target, '$.name')
    ORDER BY b.timestamp DESC LIMIT 1), '')
WHERE resource = 'alert_condition' AND cluster_id = '' AND target != '' AND json_valid(target);

-- +goose Down
DROP INDEX IF EXISTS idx_audit_resource;
ALTER TABLE audit_logs DROP COLUMN cluster_id;
DROP INDEX IF EXISTS idx_change_events_command;
ALTER TABLE change_events DROP COLUMN command_id;
ALTER TABLE change_events DROP COLUMN origin;
