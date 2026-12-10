-- AI 对话里的每条工具结果记下：读它要的权限（读回按当前权限核对）、数据档（S0 形状 / S1 内容 / S2 凭据）、
-- 用法的稳定键、没存的原因（sensitivity = 凭据档只存占位，expired = 内容档过了保留期已清）。
-- 已有的工具结果按工具名与参数回填；凭据档（容器日志、ConfigMap 内容）的原文就地清掉、只留占位。
-- 下面的工具名 → 权限 / 档 / 键的对照是写这个迁移时用法表的冻结副本（只用于回填，不参与运行时判断）；
-- 认不出的工具按「要 secret.read、内容档」，query_cluster 认不出用法的按凭据档（失败即关）。
-- 旧行的 JSON 键可能是 Go 字段名（CallID / Name / Content / IsError、ID / Params），两种都认

-- +goose Up
ALTER TABLE ai_messages ADD COLUMN view_permission TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_messages ADD COLUMN sensitivity TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_messages ADD COLUMN access_label TEXT NOT NULL DEFAULT '';
ALTER TABLE ai_messages ADD COLUMN withheld_reason TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_ai_msg_retention ON ai_messages(role, sensitivity, withheld_reason, created_at);

CREATE TEMP TABLE ai_msg_access (
	id INTEGER PRIMARY KEY,
	tool TEXT NOT NULL,
	action TEXT,
	kind TEXT,
	metric TEXT,
	perm TEXT NOT NULL DEFAULT '',
	sens TEXT NOT NULL DEFAULT '',
	label TEXT NOT NULL DEFAULT ''
);

INSERT INTO ai_msg_access (id, tool, action, kind, metric)
SELECT id, tool,
	CASE WHEN json_valid(params) THEN json_extract(params, '$.action') END,
	CASE WHEN json_valid(params) THEN json_extract(params, '$.kind') END,
	CASE WHEN json_valid(params) THEN json_extract(params, '$.metric') END
FROM (
	SELECT m.id,
		CASE WHEN json_valid(m.content) AND json_type(m.content) = 'object'
			THEN COALESCE(json_extract(m.content, '$.name'), json_extract(m.content, '$.Name'), '') ELSE '' END AS tool,
		(SELECT COALESCE(json_extract(tc.value, '$.params'), json_extract(tc.value, '$.Params'))
			FROM ai_messages a,
				json_each(CASE WHEN json_valid(a.tool_calls) AND json_type(a.tool_calls) = 'array' THEN a.tool_calls ELSE '[]' END) tc
			WHERE a.conversation_id = m.conversation_id AND a.role = 'assistant' AND a.id < m.id AND tc.type = 'object'
				AND COALESCE(json_extract(CASE WHEN tc.type = 'object' THEN tc.value END, '$.id'),
					json_extract(CASE WHEN tc.type = 'object' THEN tc.value END, '$.ID')) =
					CASE WHEN json_valid(m.content) AND json_type(m.content) = 'object'
						THEN COALESCE(json_extract(m.content, '$.callId'), json_extract(m.content, '$.CallID')) END
			ORDER BY a.id DESC LIMIT 1) AS params
	FROM ai_messages m
	WHERE m.role = 'tool'
);

UPDATE ai_msg_access SET
	perm = CASE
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
		WHEN tool IN ('list_clusters', 'get_cluster_overview', 'list_changes', 'get_cluster_risk', 'get_recent_incidents',
			'get_entity_detail', 'get_event_history', 'query_slo', 'analyze_incident', 'github_repos_for_service') THEN 'S0'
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

UPDATE ai_messages SET
	view_permission = (SELECT a.perm FROM ai_msg_access a WHERE a.id = ai_messages.id),
	sensitivity = (SELECT a.sens FROM ai_msg_access a WHERE a.id = ai_messages.id),
	access_label = (SELECT a.label FROM ai_msg_access a WHERE a.id = ai_messages.id)
WHERE role = 'tool';

-- 凭据档：原文（连同图）清掉，只留调用编号、工具名与是否失败
UPDATE ai_messages SET
	content = json_object(
		'callId', CASE WHEN json_valid(content) AND json_type(content) = 'object'
			THEN COALESCE(json_extract(content, '$.callId'), json_extract(content, '$.CallID'), '') ELSE '' END,
		'name', CASE WHEN json_valid(content) AND json_type(content) = 'object'
			THEN COALESCE(json_extract(content, '$.name'), json_extract(content, '$.Name'), '') ELSE '' END,
		'content', '',
		'isError', json(CASE WHEN json_valid(content) AND json_type(content) = 'object'
			AND COALESCE(json_extract(content, '$.isError'), json_extract(content, '$.IsError'), 0) THEN 'true' ELSE 'false' END)),
	withheld_reason = 'sensitivity'
WHERE role = 'tool' AND sensitivity = 'S2';

DROP TABLE ai_msg_access;

-- +goose Down
-- 清掉的凭据档原文无法恢复；只撤列与索引
DROP INDEX IF EXISTS idx_ai_msg_retention;
ALTER TABLE ai_messages DROP COLUMN withheld_reason;
ALTER TABLE ai_messages DROP COLUMN access_label;
ALTER TABLE ai_messages DROP COLUMN sensitivity;
ALTER TABLE ai_messages DROP COLUMN view_permission;
