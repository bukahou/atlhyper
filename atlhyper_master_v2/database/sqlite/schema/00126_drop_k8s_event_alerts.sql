-- 逐条 K8s 事件的通知去掉了：策略里的开关、库里剩下的告警（没有地方再结束它们）、规则里的这一种来源一起清。
-- 除了这一种再没有别的来源的规则整条删掉：清成空的会变成匹配全部来源。按里面的值看，不比整串文字（空格、写重了都算）。送达记录留着，标题用当时存下的那一句。

-- +goose Up
DELETE FROM alerts WHERE source = 'k8s_event';
DELETE FROM notify_rules
	WHERE sources LIKE '%"k8s_event"%'
	AND NOT EXISTS (SELECT 1 FROM json_each(notify_rules.sources) WHERE value <> 'k8s_event');
UPDATE notify_rules
	SET sources = (SELECT json_group_array(value) FROM json_each(notify_rules.sources) WHERE value <> 'k8s_event')
	WHERE sources LIKE '%"k8s_event"%';
UPDATE notify_deliveries SET title_code = '', title_params = '{}' WHERE title_code = 'k8s_event';
ALTER TABLE notify_policy DROP COLUMN k8s_event_alerts_enabled;

-- +goose Down
ALTER TABLE notify_policy ADD COLUMN k8s_event_alerts_enabled INTEGER NOT NULL DEFAULT 0;
