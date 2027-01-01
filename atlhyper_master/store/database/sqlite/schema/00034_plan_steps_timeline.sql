-- 挂在事件上、已经走过的方案：把批准、执行完成与结果补进事件时间线（与方案模块此后写的同一种类型与详情 PlanStepDetail）。
-- 不补：不挂事件的、滚动完成那一步（只决定从哪起盯）、改回中、作废、只要方案。已有同一方案同一时刻同一类型的不重复补

-- +goose Up
INSERT INTO aiops_incident_timeline (incident_id, timestamp, event_type, entity_key, detail)
SELECT p.incident_id, s.at,
	CASE s.status
		WHEN 'executing' THEN 'plan_approved'
		WHEN 'watching' THEN 'plan_executed'
		WHEN 'succeeded' THEN 'plan_succeeded'
		WHEN 'failed' THEN 'plan_failed'
		WHEN 'rolled_back' THEN 'plan_rolled_back'
		ELSE 'plan_rollback_failed'
	END,
	p.target_key,
	json_object('planId', p.id, 'change', COALESCE(json_extract(p.change_json, '$.kind'), ''),
		'actor', CASE s.status WHEN 'executing' THEN s.actor ELSE '' END, 'code', s.code)
FROM action_plan_steps s
JOIN action_plans p ON p.id = s.plan_id
JOIN aiops_incidents i ON i.id = p.incident_id
WHERE p.incident_id <> ''
	AND s.status IN ('executing', 'watching', 'succeeded', 'failed', 'rolled_back', 'rollback_failed')
	AND NOT (s.status = 'watching' AND s.code = 'rollout_done')
	AND NOT EXISTS (
		SELECT 1 FROM aiops_incident_timeline t
		WHERE t.incident_id = p.incident_id AND t.timestamp = s.at AND t.event_type LIKE 'plan_%'
			AND json_valid(t.detail) AND json_extract(t.detail, '$.planId') = p.id
	)
ORDER BY p.incident_id, s.at, s.seq;

-- +goose Down
-- 补进来的与此后方案模块写的是同一种记录，分不出来，不提供回退。
