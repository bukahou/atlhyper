-- 深度分析报告的调查步骤（investigation_steps，每轮几次工具调用）里，每次调用补上 access（要的权限与数据档）与 label（用法的稳定键）；
-- 凭据档（query_cluster 读容器日志、读 ConfigMap 内容）的结果摘要就地清空，加上 withheld（只留占位）。
-- 对照与 00039 同一份冻结副本；交报告的工具（submit_report / submit_postmortem）是形状档、不要权限。
-- 只改合法的 JSON 数组；不是数组的旧数据不动

-- +goose Up
CREATE TEMP TABLE ai_step_access (
	report_id INTEGER NOT NULL,
	round_key INTEGER NOT NULL,
	call_key INTEGER NOT NULL,
	tool TEXT NOT NULL,
	action TEXT,
	kind TEXT,
	metric TEXT,
	perm TEXT NOT NULL DEFAULT '',
	sens TEXT NOT NULL DEFAULT '',
	label TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (report_id, round_key, call_key)
);

INSERT INTO ai_step_access (report_id, round_key, call_key, tool, action, kind, metric)
SELECT report_id, round_key, call_key, tool,
	CASE WHEN json_valid(params) THEN json_extract(params, '$.action') END,
	CASE WHEN json_valid(params) THEN json_extract(params, '$.kind') END,
	CASE WHEN json_valid(params) THEN json_extract(params, '$.metric') END
FROM (
	SELECT r.id AS report_id, rd.key AS round_key, c.key AS call_key,
		COALESCE(json_extract(c.value, '$.tool'), '') AS tool,
		json_extract(c.value, '$.params') AS params
	FROM ai_reports r,
		json_each(CASE WHEN json_valid(r.investigation_steps) AND json_type(r.investigation_steps) = 'array' THEN r.investigation_steps ELSE '[]' END) rd,
		json_each(CASE WHEN rd.type = 'object' AND json_type(rd.value, '$.toolCalls') = 'array' THEN json_extract(rd.value, '$.toolCalls') ELSE '[]' END) c
	WHERE c.type = 'object'
);

UPDATE ai_step_access SET
	perm = CASE
		WHEN tool IN ('submit_report', 'submit_postmortem') THEN ''
		WHEN tool IN ('list_clusters', 'get_cluster_overview', 'list_changes') THEN 'cluster.read'
		WHEN tool IN ('get_cluster_risk', 'get_recent_incidents', 'get_entity_detail') THEN 'aiops.read'
		WHEN tool = 'get_event_history' THEN 'events.read'
		WHEN tool = 'query_slo' THEN 'slo.read'
		WHEN tool = 'query_traces' THEN 'traces.read'
		WHEN tool = 'query_logs' THEN 'logs.read'
		WHEN tool = 'analyze_incident' THEN 'ai.analyze'
		WHEN tool IN ('github_repos_for_service', 'github_read_file', 'github_search_code', 'github_recent_commits') THEN 'code.read'
		WHEN tool = 'query_cluster' THEN CASE
			WHEN action = 'get_logs' THEN 'pod.logs.read'
			WHEN action = 'get_configmap' THEN 'secret.read'
			WHEN action IN ('get', 'describe', 'list') AND kind = 'ConfigMap' THEN 'secret.read'
			WHEN action = 'get_events' THEN 'events.read'
			WHEN action IN ('get', 'describe', 'list') THEN 'workload.env.read'
			ELSE 'secret.read' END
		WHEN tool = 'show_figure' THEN CASE
			WHEN kind = 'chain' THEN 'aiops.read'
			WHEN kind = 'trace' THEN 'traces.read'
			WHEN metric IN ('node.memory', 'node.cpu', 'pod.memory') THEN 'metrics.read'
			WHEN metric = 'service.p95' THEN 'apm.summary.read'
			WHEN metric = 'slo.error_rate' THEN 'slo.read'
			ELSE 'aiops.read' END
		ELSE 'secret.read' END,
	sens = CASE
		WHEN tool IN ('submit_report', 'submit_postmortem', 'list_clusters', 'get_cluster_overview', 'list_changes', 'get_cluster_risk',
			'get_recent_incidents', 'get_entity_detail', 'get_event_history', 'query_slo', 'analyze_incident', 'github_repos_for_service') THEN 'S0'
		WHEN tool IN ('query_traces', 'query_logs', 'github_read_file', 'github_search_code', 'github_recent_commits') THEN 'S1'
		WHEN tool = 'query_cluster' THEN CASE
			WHEN action IN ('get_logs', 'get_configmap') THEN 'S2'
			WHEN action IN ('get', 'describe') AND kind = 'ConfigMap' THEN 'S2'
			WHEN action IN ('list', 'get_events') THEN 'S0'
			WHEN action IN ('get', 'describe') THEN 'S1'
			ELSE 'S2' END
		WHEN tool = 'show_figure' THEN CASE WHEN kind = 'trace' THEN 'S1' ELSE 'S0' END
		ELSE 'S1' END,
	label = CASE
		WHEN tool = 'query_traces' THEN 'traces'
		WHEN tool = 'query_logs' THEN 'logs'
		WHEN tool IN ('github_read_file', 'github_search_code', 'github_recent_commits') THEN 'code'
		WHEN tool = 'query_cluster' THEN CASE
			WHEN action = 'get_logs' THEN 'container_logs'
			WHEN action = 'get_configmap' THEN 'configmap_data'
			WHEN action IN ('get', 'describe') AND kind = 'ConfigMap' THEN 'configmap_data'
			WHEN action IN ('get', 'describe') THEN 'workload_object'
			ELSE '' END
		WHEN tool = 'show_figure' AND kind = 'trace' THEN 'traces'
		ELSE '' END;

-- 按原顺序重建：每轮的 toolCalls 里每次调用补 access / label，凭据档清摘要、加 withheld
UPDATE ai_reports SET investigation_steps = (
	SELECT json_group_array(json(CASE
		WHEN rd.type = 'object' AND json_type(rd.value, '$.toolCalls') = 'array' THEN json_set(rd.value, '$.toolCalls', json((
			SELECT json_group_array(json(CASE
				WHEN c.type <> 'object' THEN json_quote(c.value)
				WHEN a.sens = 'S2' THEN json_set(c.value,
					'$.access', json_object('permission', a.perm, 'sensitivity', a.sens),
					'$.label', a.label,
					'$.resultSummary', '',
					'$.withheld', json_object('reason', 'sensitivity', 'label', a.label))
				ELSE json_set(c.value,
					'$.access', json_object('permission', a.perm, 'sensitivity', a.sens),
					'$.label', a.label)
				END) ORDER BY c.key)
			FROM json_each(json_extract(rd.value, '$.toolCalls')) c
			LEFT JOIN ai_step_access a ON a.report_id = ai_reports.id AND a.round_key = rd.key AND a.call_key = c.key)))
		WHEN rd.type = 'object' THEN rd.value
		ELSE json_quote(rd.value)
		END) ORDER BY rd.key)
	FROM json_each(ai_reports.investigation_steps) rd)
WHERE id IN (SELECT DISTINCT report_id FROM ai_step_access);

DROP TABLE ai_step_access;

-- +goose Down
-- 清掉的凭据档摘要无法恢复；补上的 access / label / withheld 留在 JSON 里（读的一侧不认这几个键时忽略）
SELECT 1;
