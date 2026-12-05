-- 自带检测「从外面打不开」「证书快到期」改为开事件（与告警条件同一套推进）：
-- 事件记下开立它的那一项与域名；判断进度（与条件共用一张表，主键是拼出来的键）另记这两项，恢复时读列、不从键里解析。
-- 这两项不再单独发探测告警：还在持续的探测告警就地结束，不发恢复通知（还打不开的，下一轮会开事件并通知）

-- +goose Up
ALTER TABLE aiops_incidents ADD COLUMN detector_key TEXT NOT NULL DEFAULT '';
ALTER TABLE aiops_incidents ADD COLUMN detector_target TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_condition_progress ADD COLUMN detector_key TEXT NOT NULL DEFAULT '';
ALTER TABLE alert_condition_progress ADD COLUMN detector_target TEXT NOT NULL DEFAULT '';
UPDATE alerts
SET status = 'resolved', kind = 'resolved',
	ends_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now'), updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
WHERE source = 'probe' AND status = 'firing';

-- +goose Down
ALTER TABLE alert_condition_progress DROP COLUMN detector_target;
ALTER TABLE alert_condition_progress DROP COLUMN detector_key;
ALTER TABLE aiops_incidents DROP COLUMN detector_target;
ALTER TABLE aiops_incidents DROP COLUMN detector_key;
