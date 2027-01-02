-- +goose Up
-- 主库的全部表（身份内核自己的表除外，它们由内核给的语句建）。与 SQLite 那一份逐列相同，不同的只有：
--   进主键、索引、外键的与只放代号、编号、时刻的列是 VARCHAR，其余文字是 LONGTEXT；超长时报错，不截断（连接里开着严格模式）
--   只管一部分行的唯一索引 MySQL 没有：用算出来的列代替，不归它管的那些行算出来是 NULL，NULL 不算重复
--   排序规则一律 utf8mb4_bin：区分大小写、按字节比，时刻是 UTC 的文字，按字面比就是按先后
--   复发日志的表也在这里（SQLite 的在主库旁边自己的一个文件里），多一列 recorded：记下的先后
--   放大段文字的列没有默认值，空数组、空对象的写成算出来的（JSON_ARRAY()、JSON_OBJECT()）：TiDB 只认这样的。写入的语句把没有默认值的列都写上
--   自增的表末尾都带着 AUTO_ID_CACHE 1（MySQL 当注释）：TiDB 默认每个节点各领一段号，几个节点时后写的号不一定更大，而有好几处把号当先后用
-- 每一句都能再执行一次（IF NOT EXISTS）：MySQL 建表不在事务里，中途断掉时下次启动从头再来，已经建好的跳过

CREATE TABLE IF NOT EXISTS account_mails (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  kind VARCHAR(64) NOT NULL,
  status VARCHAR(128) NOT NULL CHECK (status IN ('sending', 'success', 'failed')),
  error_kind VARCHAR(128) NOT NULL DEFAULT '',
  sent_at VARCHAR(40) NOT NULL,
  CHECK (status = 'failed' OR error_kind = ''),
  KEY account_mails_kind (kind, sent_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS action_plan_steps (
  plan_id VARCHAR(128) NOT NULL,
  seq BIGINT NOT NULL,
  at VARCHAR(40) NOT NULL,
  status VARCHAR(128) NOT NULL,
  actor LONGTEXT NOT NULL,
  command_id VARCHAR(128) NOT NULL DEFAULT '',
  code LONGTEXT NOT NULL,
  confirmed_by LONGTEXT NOT NULL,
  unmet LONGTEXT NOT NULL,
  detail LONGTEXT NOT NULL,
  PRIMARY KEY (plan_id, seq),
  KEY idx_action_plan_steps_command (command_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS action_plans (
  id VARCHAR(128) NOT NULL PRIMARY KEY,
  cluster_id VARCHAR(128) NOT NULL,
  incident_id VARCHAR(128) NOT NULL DEFAULT '',
  source VARCHAR(128) NOT NULL,
  report_id BIGINT NOT NULL DEFAULT 0,
  title LONGTEXT NOT NULL,
  rationale LONGTEXT NOT NULL,
  change_json LONGTEXT NOT NULL,
  before_json LONGTEXT NOT NULL,
  criteria_json LONGTEXT NOT NULL DEFAULT (JSON_ARRAY()),
  watch_seconds BIGINT NOT NULL,
  reversible BIGINT NOT NULL,
  status VARCHAR(32) NOT NULL,
  target_key VARCHAR(512) NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  approved_by LONGTEXT NOT NULL,
  approved_at VARCHAR(40) NOT NULL DEFAULT '',
  criteria_note LONGTEXT NOT NULL,
  reason_json LONGTEXT NOT NULL,
  approval_gaps LONGTEXT NOT NULL,
  target_uid VARCHAR(128) NOT NULL DEFAULT '',
  target_created_at VARCHAR(40) NOT NULL DEFAULT '',
  after_rollback LONGTEXT NOT NULL,
  needs_verification LONGTEXT NOT NULL,
  evidence_json LONGTEXT NOT NULL,
  inflight TINYINT AS (CASE WHEN status IN ('executing', 'watching', 'rolling_back') THEN 1 END) VIRTUAL,
  KEY idx_action_plans_incident (cluster_id, incident_id),
  UNIQUE KEY idx_action_plans_inflight (cluster_id, target_key, inflight),
  KEY idx_action_plans_target (cluster_id, target_key, status),
  KEY idx_action_plans_unverified (cluster_id, target_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS ai_autonomy (
  id BIGINT NOT NULL PRIMARY KEY CHECK (id = 1),
  propose_plans BIGINT NOT NULL DEFAULT 0,
  auto_execute BIGINT NOT NULL DEFAULT 0,
  allowlist LONGTEXT NOT NULL DEFAULT (JSON_ARRAY()),
  updated_at VARCHAR(40) NOT NULL,
  updated_by LONGTEXT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS ai_conversations (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  user_id BIGINT NOT NULL,
  cluster_id VARCHAR(128) NOT NULL,
  title LONGTEXT,
  message_count BIGINT DEFAULT 0,
  total_input_tokens BIGINT DEFAULT 0,
  total_output_tokens BIGINT DEFAULT 0,
  total_tool_calls BIGINT DEFAULT 0,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  KEY idx_ai_conv_cluster (cluster_id),
  KEY idx_ai_conv_user (user_id, updated_at DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS ai_keys (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name LONGTEXT NOT NULL,
  provider VARCHAR(128) NOT NULL,
  base_url LONGTEXT NOT NULL,
  api_key LONGTEXT NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  created_by BIGINT NOT NULL DEFAULT 0,
  updated_at VARCHAR(40) NOT NULL,
  updated_by BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS ai_messages (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  conversation_id BIGINT NOT NULL,
  role VARCHAR(32) NOT NULL,
  content LONGTEXT NOT NULL,
  tool_calls LONGTEXT,
  created_at VARCHAR(40) NOT NULL,
  refs LONGTEXT NOT NULL,
  view_permission LONGTEXT NOT NULL,
  sensitivity VARCHAR(128) NOT NULL DEFAULT '',
  access_label LONGTEXT NOT NULL,
  withheld_reason VARCHAR(128) NOT NULL DEFAULT '',
  redactions LONGTEXT NOT NULL,
  narrowed LONGTEXT NOT NULL,
  end_reason VARCHAR(128) NOT NULL DEFAULT '',
  history_incomplete BIGINT NOT NULL DEFAULT 0,
  FOREIGN KEY (conversation_id) REFERENCES ai_conversations(id) ON DELETE CASCADE,
  KEY idx_ai_msg_conv (conversation_id, created_at),
  KEY idx_ai_msg_retention (role, sensitivity, withheld_reason, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS ai_provider_models (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  provider VARCHAR(64) NOT NULL,
  model VARCHAR(255) NOT NULL,
  display_name LONGTEXT,
  is_default BIGINT DEFAULT 0,
  sort_order BIGINT DEFAULT 0,
  context_window BIGINT DEFAULT 0,
  created_at VARCHAR(40) NOT NULL,
  UNIQUE KEY uq_ai_provider_models (provider, model),
  KEY idx_ai_models_provider (provider, sort_order)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS ai_providers (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name LONGTEXT NOT NULL,
  model LONGTEXT NOT NULL,
  description LONGTEXT,
  roles LONGTEXT DEFAULT (JSON_ARRAY()),
  context_window_override BIGINT DEFAULT 0,
  total_requests BIGINT DEFAULT 0,
  total_tokens BIGINT DEFAULT 0,
  total_cost DOUBLE DEFAULT 0,
  last_used_at VARCHAR(40),
  last_error LONGTEXT,
  last_error_at VARCHAR(40),
  status VARCHAR(128) DEFAULT 'unknown',
  status_checked_at VARCHAR(40),
  created_at VARCHAR(40) NOT NULL,
  created_by BIGINT,
  updated_at VARCHAR(40) NOT NULL,
  updated_by BIGINT,
  deleted_at VARCHAR(40),
  key_id BIGINT,
  KEY idx_ai_provider_deleted (deleted_at),
  KEY idx_ai_providers_key (key_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS ai_reports (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  incident_id VARCHAR(128),
  cluster_id VARCHAR(128) NOT NULL,
  role VARCHAR(32) NOT NULL,
  `trigger` LONGTEXT NOT NULL,
  summary LONGTEXT,
  root_cause_analysis LONGTEXT,
  recommendations LONGTEXT,
  similar_incidents LONGTEXT,
  investigation_steps LONGTEXT,
  evidence_chain LONGTEXT,
  provider_name LONGTEXT,
  model LONGTEXT,
  input_tokens BIGINT DEFAULT 0,
  output_tokens BIGINT DEFAULT 0,
  duration_ms BIGINT DEFAULT 0,
  created_at VARCHAR(40) NOT NULL,
  findings LONGTEXT NOT NULL,
  proposals LONGTEXT NOT NULL,
  requested_by LONGTEXT NOT NULL,
  note LONGTEXT NOT NULL,
  incident_severity VARCHAR(128) NOT NULL DEFAULT '',
  incident_members BIGINT NOT NULL DEFAULT 0,
  evidence_at VARCHAR(40) NOT NULL DEFAULT '',
  outdated LONGTEXT NOT NULL,
  KEY idx_ai_reports_cluster (cluster_id, role, created_at DESC),
  KEY idx_ai_reports_incident (incident_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS ai_role_budget (
  role VARCHAR(32) NOT NULL PRIMARY KEY,
  daily_input_token_limit BIGINT DEFAULT 0,
  daily_output_token_limit BIGINT DEFAULT 0,
  daily_call_limit BIGINT DEFAULT 0,
  daily_input_tokens_used BIGINT DEFAULT 0,
  daily_output_tokens_used BIGINT DEFAULT 0,
  daily_calls_used BIGINT DEFAULT 0,
  daily_reset_at VARCHAR(40),
  monthly_input_token_limit BIGINT DEFAULT 0,
  monthly_output_token_limit BIGINT DEFAULT 0,
  monthly_call_limit BIGINT DEFAULT 0,
  monthly_input_tokens_used BIGINT DEFAULT 0,
  monthly_output_tokens_used BIGINT DEFAULT 0,
  monthly_calls_used BIGINT DEFAULT 0,
  monthly_reset_at VARCHAR(40),
  fallback_provider_id BIGINT,
  auto_trigger_min_severity VARCHAR(128) DEFAULT 'critical',
  auto_trigger_mode VARCHAR(128) DEFAULT 'auto',
  schedule_start_time VARCHAR(128) DEFAULT '',
  schedule_end_time VARCHAR(128) DEFAULT '',
  updated_at VARCHAR(40) NOT NULL,
  daily_cache_read_tokens_used BIGINT NOT NULL DEFAULT 0,
  monthly_cache_read_tokens_used BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS aiops_baseline_states (
  cluster_id VARCHAR(128) NOT NULL,
  entity_key VARCHAR(512) NOT NULL,
  metric_name VARCHAR(128) NOT NULL,
  ema DOUBLE NOT NULL,
  variance DOUBLE NOT NULL,
  count BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  clean_ema DOUBLE,
  clean_variance DOUBLE,
  clean_since BIGINT,
  PRIMARY KEY (cluster_id, entity_key, metric_name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS aiops_dependency_graph_snapshots (
  cluster_id VARCHAR(128) NOT NULL PRIMARY KEY,
  snapshot LONGBLOB NOT NULL,
  created_at VARCHAR(40)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS aiops_incidents (
  id VARCHAR(128) NOT NULL PRIMARY KEY,
  cluster_id VARCHAR(128) NOT NULL,
  state VARCHAR(32) NOT NULL DEFAULT 'firing',
  severity VARCHAR(128) NOT NULL DEFAULT 'low',
  subject VARCHAR(512) NOT NULL,
  root_cause LONGTEXT,
  peak_risk DOUBLE NOT NULL DEFAULT 0,
  started_at VARCHAR(40) NOT NULL,
  escalated_at VARCHAR(40),
  resolved_at VARCHAR(40),
  close_reason VARCHAR(128) NOT NULL DEFAULT '',
  duration_s BIGINT NOT NULL DEFAULT 0,
  recurrence BIGINT NOT NULL DEFAULT 0,
  summary LONGTEXT,
  created_at VARCHAR(40) NOT NULL,
  source VARCHAR(128) NOT NULL DEFAULT 'detected',
  condition_id VARCHAR(128) NOT NULL DEFAULT '',
  detector_key VARCHAR(128) NOT NULL DEFAULT '',
  detector_target LONGTEXT NOT NULL,
  previous_incident_id VARCHAR(128) NOT NULL DEFAULT '',
  cogroup_id VARCHAR(128) NOT NULL DEFAULT '',
  cogroup_rule LONGTEXT NOT NULL,
  expected_kind LONGTEXT NOT NULL,
  expected_ref LONGTEXT NOT NULL,
  expected_label LONGTEXT NOT NULL,
  expected_until VARCHAR(40),
  expected_overdue_at VARCHAR(40),
  happened LONGTEXT NOT NULL,
  times_real BIGINT NOT NULL DEFAULT 0,
  blamed LONGTEXT NOT NULL,
  KEY idx_aiops_incidents_cluster (cluster_id, started_at DESC),
  KEY idx_aiops_incidents_cogroup (cogroup_id),
  KEY idx_aiops_incidents_previous (previous_incident_id),
  KEY idx_aiops_incidents_state (state),
  KEY idx_aiops_incidents_subject (cluster_id, subject, started_at DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS aiops_memory_trends (
  cluster_id VARCHAR(128) NOT NULL PRIMARY KEY,
  trends LONGBLOB NOT NULL,
  saved_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS alert_condition_progress (
  condition_id VARCHAR(128) NOT NULL PRIMARY KEY,
  cluster_id LONGTEXT NOT NULL,
  phase VARCHAR(128) NOT NULL,
  breach_since VARCHAR(40),
  clear_since VARCHAR(40),
  recovering_at VARCHAR(40),
  incident_id VARCHAR(128) NOT NULL DEFAULT '',
  recurrence BIGINT NOT NULL DEFAULT 0,
  occurrences LONGTEXT NOT NULL DEFAULT (JSON_ARRAY()),
  subject LONGTEXT NOT NULL,
  root_cause LONGTEXT NOT NULL,
  severity VARCHAR(128) NOT NULL DEFAULT '',
  evaluated_at VARCHAR(40) NOT NULL,
  detector_key VARCHAR(128) NOT NULL DEFAULT '',
  detector_target LONGTEXT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS alert_conditions (
  id VARCHAR(128) NOT NULL PRIMARY KEY,
  cluster_id VARCHAR(128) NOT NULL,
  name LONGTEXT NOT NULL,
  source VARCHAR(128) NOT NULL,
  target_json LONGTEXT NOT NULL,
  metric LONGTEXT NOT NULL,
  op VARCHAR(128) NOT NULL,
  threshold DOUBLE NOT NULL,
  unit VARCHAR(128) NOT NULL,
  for_seconds BIGINT NOT NULL,
  severity VARCHAR(128) NOT NULL,
  enabled BIGINT NOT NULL,
  created_by LONGTEXT NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  KEY idx_alert_conditions_cluster (cluster_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS alerts (
  fingerprint VARCHAR(128) NOT NULL PRIMARY KEY,
  source VARCHAR(128) NOT NULL,
  cluster_id VARCHAR(128) NOT NULL,
  severity VARCHAR(128) NOT NULL,
  status VARCHAR(32) NOT NULL,
  kind VARCHAR(128) NOT NULL,
  title LONGTEXT NOT NULL,
  summary LONGTEXT NOT NULL,
  labels LONGTEXT NOT NULL DEFAULT (JSON_OBJECT()),
  details LONGTEXT NOT NULL DEFAULT (JSON_OBJECT()),
  starts_at VARCHAR(40) NOT NULL,
  ends_at VARCHAR(40),
  updated_at VARCHAR(40) NOT NULL,
  last_notified_at VARCHAR(40),
  last_notified_kind VARCHAR(128) NOT NULL DEFAULT '',
  last_notified_severity VARCHAR(128) NOT NULL DEFAULT '',
  notify_count BIGINT NOT NULL DEFAULT 0,
  suppressed_by LONGTEXT NOT NULL,
  silenced_by BIGINT NOT NULL DEFAULT 0,
  reoccurrences BIGINT NOT NULL DEFAULT 0,
  reoccur_notified_at VARCHAR(40),
  resolve_held_until VARCHAR(40),
  settled_at VARCHAR(40),
  summary_facts LONGTEXT NOT NULL,
  worsened_at VARCHAR(40),
  first_told_at VARCHAR(40),
  change_told_at VARCHAR(40),
  KEY idx_alerts_status_cluster (status, cluster_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS audit_logs (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  timestamp VARCHAR(40) NOT NULL,
  user_id BIGINT,
  username LONGTEXT,
  role BIGINT,
  source VARCHAR(128),
  action LONGTEXT,
  resource VARCHAR(512),
  method VARCHAR(128),
  path LONGTEXT NOT NULL,
  request_body LONGTEXT,
  status_code BIGINT,
  success BIGINT,
  error_message LONGTEXT,
  ip LONGTEXT,
  user_agent LONGTEXT,
  duration_ms BIGINT,
  command_id VARCHAR(128) NOT NULL DEFAULT '',
  target LONGTEXT NOT NULL,
  cluster_id LONGTEXT NOT NULL,
  plan_gaps LONGTEXT NOT NULL,
  folded_count BIGINT NOT NULL DEFAULT 0,
  KEY idx_audit_resource (resource, timestamp DESC),
  KEY idx_audit_timestamp (timestamp DESC),
  KEY idx_audit_user (user_id, timestamp DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS capacity_results (
  cluster_id VARCHAR(128) NOT NULL,
  kind VARCHAR(64) NOT NULL,
  `key` VARCHAR(512) NOT NULL,
  computed_at VARCHAR(40) NOT NULL,
  result_json LONGTEXT NOT NULL,
  PRIMARY KEY (cluster_id, kind, `key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS change_events (
  id VARCHAR(128) NOT NULL PRIMARY KEY,
  cluster_id VARCHAR(128) NOT NULL,
  at VARCHAR(40) NOT NULL,
  kind VARCHAR(128) NOT NULL,
  entity_key VARCHAR(512) NOT NULL,
  detail LONGTEXT NOT NULL DEFAULT (JSON_OBJECT()),
  actor LONGTEXT NOT NULL,
  source VARCHAR(128) NOT NULL,
  origin LONGTEXT NOT NULL,
  command_id VARCHAR(128) NOT NULL DEFAULT '',
  release_check LONGTEXT NOT NULL,
  KEY idx_change_events_cluster_at (cluster_id, at),
  KEY idx_change_events_command (cluster_id, command_id),
  KEY idx_change_events_entity (cluster_id, entity_key, at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS cluster_entry_components (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  cluster_id VARCHAR(128) NOT NULL,
  namespace VARCHAR(63) NOT NULL,
  kind VARCHAR(63) NOT NULL,
  name VARCHAR(253) NOT NULL,
  note LONGTEXT NOT NULL,
  created_by LONGTEXT NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  UNIQUE KEY uq_cluster_entry_components (cluster_id, namespace, kind, name)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS cluster_events (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  dedup_key VARCHAR(128) NOT NULL UNIQUE,
  cluster_id VARCHAR(128) NOT NULL,
  namespace LONGTEXT NOT NULL,
  name LONGTEXT NOT NULL,
  type VARCHAR(128) NOT NULL DEFAULT 'Warning',
  reason VARCHAR(128) NOT NULL,
  message LONGTEXT,
  source_component LONGTEXT,
  source_host LONGTEXT,
  involved_kind VARCHAR(63),
  involved_name VARCHAR(253),
  involved_namespace VARCHAR(63),
  first_timestamp VARCHAR(40) NOT NULL,
  last_timestamp VARCHAR(40) NOT NULL,
  count BIGINT DEFAULT 1,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  KEY idx_events_cluster_time (cluster_id, last_timestamp DESC),
  KEY idx_events_involved (cluster_id, involved_kind, involved_namespace, involved_name),
  KEY idx_events_reason (cluster_id, reason, last_timestamp DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS cluster_watch_started (
  cluster_id VARCHAR(128) NOT NULL PRIMARY KEY,
  started_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS clusters (
  cluster_id VARCHAR(128) NOT NULL PRIMARY KEY,
  name LONGTEXT NOT NULL,
  description LONGTEXT NOT NULL,
  token_hash VARCHAR(128) NOT NULL DEFAULT '',
  token_prefix VARCHAR(128) NOT NULL DEFAULT '',
  token_issued_at VARCHAR(40),
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  issued_token_hash VARCHAR(128) AS (CASE WHEN token_hash <> '' THEN token_hash END) VIRTUAL,
  UNIQUE KEY idx_clusters_token_hash (issued_token_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS code_registrations (
  namespace VARCHAR(255) NOT NULL,
  service VARCHAR(255) NOT NULL,
  environment VARCHAR(128),
  repo LONGTEXT NOT NULL,
  subdir LONGTEXT NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  environment_key VARCHAR(129) AS (IFNULL(CONCAT('=', environment), '')) VIRTUAL,
  UNIQUE KEY ux_code_registrations (namespace, service, environment_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS command_history (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  command_id VARCHAR(128) NOT NULL UNIQUE,
  cluster_id VARCHAR(128) NOT NULL,
  source VARCHAR(128),
  user_id BIGINT,
  action LONGTEXT NOT NULL,
  target_kind LONGTEXT,
  target_namespace LONGTEXT,
  target_name LONGTEXT,
  params LONGTEXT,
  status VARCHAR(128) NOT NULL,
  result LONGTEXT,
  error_message LONGTEXT,
  created_at VARCHAR(40) NOT NULL,
  started_at VARCHAR(40),
  finished_at VARCHAR(40),
  duration_ms BIGINT,
  issuer LONGTEXT NOT NULL,
  conflict_result LONGTEXT NOT NULL,
  conflict_at VARCHAR(40) NOT NULL DEFAULT '',
  KEY idx_cmd_cluster (cluster_id, created_at DESC)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS conformance_reports (
  cluster_id VARCHAR(128) NOT NULL PRIMARY KEY,
  checked_at VARCHAR(40) NOT NULL,
  report_json LONGTEXT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS day_stats (
  cluster_id VARCHAR(128) NOT NULL,
  part VARCHAR(64) NOT NULL,
  day VARCHAR(40) NOT NULL,
  scheme BIGINT NOT NULL,
  source_rows BIGINT NOT NULL,
  hours BIGINT NOT NULL,
  payload LONGBLOB NOT NULL,
  computed_at VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, part, day)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS error_group_episodes (
  cluster_id VARCHAR(128) NOT NULL,
  fingerprint VARCHAR(128) NOT NULL,
  started_at VARCHAR(40) NOT NULL,
  ended_at VARCHAR(40) NOT NULL DEFAULT '',
  count BIGINT NOT NULL,
  incident_id VARCHAR(128) NOT NULL DEFAULT '',
  PRIMARY KEY (cluster_id, fingerprint, started_at),
  KEY idx_error_group_episodes_open (cluster_id, ended_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS error_group_progress (
  cluster_id VARCHAR(128) NOT NULL PRIMARY KEY,
  refreshed_until VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS error_groups (
  cluster_id VARCHAR(128) NOT NULL,
  fingerprint VARCHAR(128) NOT NULL,
  service LONGTEXT NOT NULL,
  namespace LONGTEXT NOT NULL,
  error_type LONGTEXT NOT NULL,
  operation LONGTEXT NOT NULL,
  first_seen VARCHAR(40) NOT NULL,
  last_seen VARCHAR(40) NOT NULL,
  known_by LONGTEXT NOT NULL,
  known_at VARCHAR(40) NOT NULL DEFAULT '',
  peer LONGTEXT NOT NULL,
  class VARCHAR(128) NOT NULL DEFAULT '',
  scheme BIGINT NOT NULL DEFAULT 0,
  status_code BIGINT NOT NULL DEFAULT 0,
  method VARCHAR(128) NOT NULL DEFAULT '',
  environment LONGTEXT NOT NULL,
  legacy_fingerprint VARCHAR(128) NOT NULL DEFAULT '',
  split_from VARCHAR(128) NOT NULL DEFAULT '',
  PRIMARY KEY (cluster_id, fingerprint),
  KEY idx_error_groups_legacy (cluster_id, legacy_fingerprint),
  KEY idx_error_groups_split_from (cluster_id, split_from)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS github_installations (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  installation_id BIGINT NOT NULL UNIQUE,
  account_login LONGTEXT NOT NULL,
  created_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS hour_stats (
  cluster_id VARCHAR(128) NOT NULL,
  part VARCHAR(64) NOT NULL,
  hour VARCHAR(40) NOT NULL,
  scheme BIGINT NOT NULL,
  source_rows BIGINT NOT NULL,
  payload LONGBLOB NOT NULL,
  computed_at VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, part, hour),
  KEY idx_hour_stats_part_hour (part, hour)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS image_meta (
  digest VARCHAR(128) NOT NULL,
  platform VARCHAR(128) NOT NULL DEFAULT '',
  repository LONGTEXT NOT NULL,
  source VARCHAR(128) NOT NULL DEFAULT '',
  revision LONGTEXT NOT NULL,
  source_from VARCHAR(128) NOT NULL DEFAULT '',
  revision_from VARCHAR(128) NOT NULL DEFAULT '',
  status VARCHAR(128) NOT NULL,
  attempts BIGINT NOT NULL DEFAULT 0,
  fetched_at VARCHAR(40) NOT NULL,
  PRIMARY KEY (digest, platform)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS incident_owner_versions (
  incident_id VARCHAR(128) NOT NULL PRIMARY KEY,
  version BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS incident_owners (
  incident_id VARCHAR(128) NOT NULL PRIMARY KEY,
  user_id BIGINT NOT NULL,
  name LONGTEXT NOT NULL,
  claimed_at VARCHAR(40) NOT NULL,
  awaiting BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS incident_postmortems (
  incident_id VARCHAR(128) NOT NULL PRIMARY KEY,
  cluster_id LONGTEXT NOT NULL,
  status VARCHAR(128) NOT NULL,
  times_json LONGTEXT NOT NULL,
  sections_json LONGTEXT NOT NULL DEFAULT (JSON_OBJECT()),
  items_json LONGTEXT NOT NULL DEFAULT (JSON_ARRAY()),
  draft_model LONGTEXT NOT NULL,
  drafted_at VARCHAR(40) NOT NULL DEFAULT '',
  draft_error LONGTEXT NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  confirmed_by LONGTEXT NOT NULL,
  confirmed_at VARCHAR(40) NOT NULL DEFAULT '',
  skip_reason LONGTEXT NOT NULL,
  draft_evidence_at VARCHAR(40) NOT NULL DEFAULT '',
  draft_report_id BIGINT NOT NULL DEFAULT 0,
  edited BIGINT NOT NULL DEFAULT 0
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS known_service_envs (
  cluster_id VARCHAR(128) NOT NULL,
  namespace VARCHAR(255) NOT NULL,
  service VARCHAR(255) NOT NULL,
  k8s_namespace VARCHAR(63) NOT NULL,
  environment LONGTEXT NOT NULL,
  last_seen VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, namespace, service, k8s_namespace)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS machine_auto_update (
  cluster_id VARCHAR(128) NOT NULL PRIMARY KEY
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS machines (
  id VARCHAR(64) NOT NULL PRIMARY KEY,
  cluster_id VARCHAR(128) NOT NULL,
  name VARCHAR(255) NOT NULL,
  token_hash VARCHAR(128) NOT NULL,
  token_issued_at VARCHAR(40) NOT NULL,
  sometimes_off BIGINT NOT NULL DEFAULT 0 CHECK (sometimes_off IN (0, 1)),
  created_by LONGTEXT NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  last_seen_at VARCHAR(40),
  revoked_at VARCHAR(40),
  collect LONGTEXT NOT NULL,
  installed LONGTEXT NOT NULL,
  active TINYINT AS (CASE WHEN revoked_at IS NULL THEN 1 END) VIRTUAL,
  CHECK ((revoked_at IS NULL) = (token_hash != '')),
  UNIQUE KEY machines_name (cluster_id, name, active),
  UNIQUE KEY machines_token (token_hash, active)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS maintenance_windows (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name LONGTEXT NOT NULL,
  cluster_id LONGTEXT NOT NULL,
  namespace LONGTEXT NOT NULL,
  subject LONGTEXT NOT NULL,
  kind VARCHAR(128) NOT NULL CHECK (kind IN ('once', 'weekly')),
  starts_at VARCHAR(40),
  ends_at VARCHAR(40),
  weekdays LONGTEXT NOT NULL DEFAULT (JSON_ARRAY()),
  start_time VARCHAR(128) NOT NULL DEFAULT '',
  duration_minutes BIGINT NOT NULL DEFAULT 0,
  time_zone VARCHAR(128) NOT NULL DEFAULT '',
  enabled BIGINT NOT NULL,
  created_by LONGTEXT NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  CHECK (kind != 'once' OR (starts_at IS NOT NULL AND ends_at IS NOT NULL AND starts_at < ends_at)),
  CHECK (kind != 'weekly' OR (weekdays != '[]' AND start_time != '' AND duration_minutes > 0 AND time_zone != ''))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS new_usuals (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  cluster_id LONGTEXT NOT NULL,
  service_key LONGTEXT NOT NULL,
  entity_key LONGTEXT NOT NULL,
  metric LONGTEXT NOT NULL,
  incident_id VARCHAR(128) NOT NULL,
  numbers LONGTEXT NOT NULL,
  accepted_ms_p99 DOUBLE NOT NULL DEFAULT 0,
  accepted_by LONGTEXT NOT NULL,
  accepted_at VARCHAR(40) NOT NULL,
  ended_at VARCHAR(40),
  end_reason VARCHAR(128) NOT NULL DEFAULT '',
  ended_by LONGTEXT NOT NULL,
  KEY idx_new_usuals_accepted (accepted_at),
  KEY idx_new_usuals_incident (incident_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS node_boots (
  cluster_id VARCHAR(128) NOT NULL,
  node VARCHAR(253) NOT NULL,
  boot_id VARCHAR(128) NOT NULL DEFAULT '',
  kernel_version LONGTEXT NOT NULL,
  seen_at VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, node)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS notify_deliveries (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  batch_id VARCHAR(128) NOT NULL,
  fingerprint VARCHAR(128) NOT NULL,
  alert_title LONGTEXT NOT NULL,
  receiver_id BIGINT NOT NULL DEFAULT 0,
  receiver_name LONGTEXT NOT NULL,
  receiver_type VARCHAR(128) NOT NULL DEFAULT '',
  kind VARCHAR(128) NOT NULL,
  status VARCHAR(32) NOT NULL,
  attempts BIGINT NOT NULL DEFAULT 0,
  last_error LONGTEXT NOT NULL,
  next_attempt_at VARCHAR(40),
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  incident_id VARCHAR(128) NOT NULL DEFAULT '',
  error_kind VARCHAR(128) NOT NULL DEFAULT '',
  title_code VARCHAR(128) NOT NULL DEFAULT '',
  title_params LONGTEXT NOT NULL DEFAULT (JSON_OBJECT()),
  message_subject LONGTEXT NOT NULL,
  message_body LONGTEXT NOT NULL,
  message_format VARCHAR(128) NOT NULL DEFAULT '',
  reoccurrences BIGINT NOT NULL DEFAULT 0,
  what LONGTEXT NOT NULL,
  KEY idx_notify_deliveries_batch (batch_id),
  KEY idx_notify_deliveries_created (created_at DESC),
  KEY idx_notify_deliveries_fingerprint (fingerprint),
  KEY idx_notify_deliveries_status_next (status, next_attempt_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS notify_detectors (
  `key` VARCHAR(255) NOT NULL PRIMARY KEY,
  enabled BIGINT NOT NULL,
  updated_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS notify_notices (
  id VARCHAR(128) NOT NULL PRIMARY KEY,
  kind VARCHAR(128) NOT NULL,
  cluster_id LONGTEXT NOT NULL,
  incident_id VARCHAR(128) NOT NULL,
  severity VARCHAR(128) NOT NULL,
  subject LONGTEXT NOT NULL,
  title LONGTEXT NOT NULL,
  details LONGTEXT NOT NULL DEFAULT (JSON_OBJECT()),
  created_at VARCHAR(40) NOT NULL,
  KEY idx_notify_notices_created (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS notify_policy (
  id BIGINT NOT NULL PRIMARY KEY CHECK (id = 1),
  incident_alerts_enabled BIGINT NOT NULL DEFAULT 1,
  min_severity VARCHAR(128) NOT NULL DEFAULT 'low',
  notify_resolved BIGINT NOT NULL DEFAULT 1,
  warning_flap_threshold BIGINT NOT NULL DEFAULT 3,
  group_wait_seconds BIGINT NOT NULL DEFAULT 30,
  group_interval_seconds BIGINT NOT NULL DEFAULT 300,
  repeat_interval_seconds BIGINT NOT NULL DEFAULT 14400,
  default_receiver_ids LONGTEXT NOT NULL DEFAULT (JSON_ARRAY()),
  updated_at VARCHAR(40) NOT NULL,
  reoccur_window_seconds BIGINT NOT NULL DEFAULT 3600,
  reoccur_settle_seconds BIGINT NOT NULL DEFAULT 1800,
  reoccur_notice_interval_seconds BIGINT NOT NULL DEFAULT 1800
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS notify_receivers (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name VARCHAR(255) NOT NULL UNIQUE,
  type VARCHAR(128) NOT NULL,
  enabled BIGINT NOT NULL DEFAULT 1,
  config LONGTEXT NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS notify_rules (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  name LONGTEXT NOT NULL,
  position BIGINT NOT NULL,
  enabled BIGINT NOT NULL DEFAULT 1,
  cluster_ids LONGTEXT NOT NULL DEFAULT (JSON_ARRAY()),
  sources LONGTEXT NOT NULL DEFAULT (JSON_ARRAY()),
  min_severity VARCHAR(128) NOT NULL DEFAULT 'low',
  receiver_ids LONGTEXT NOT NULL DEFAULT (JSON_ARRAY()),
  group_wait_seconds BIGINT,
  group_interval_seconds BIGINT,
  repeat_interval_seconds BIGINT,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS notify_silences (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  cluster_id LONGTEXT NOT NULL,
  namespace LONGTEXT NOT NULL,
  subject LONGTEXT NOT NULL,
  starts_at VARCHAR(40) NOT NULL,
  ends_at VARCHAR(40) NOT NULL,
  comment LONGTEXT NOT NULL,
  created_by LONGTEXT NOT NULL,
  created_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS notify_smtp (
  id BIGINT NOT NULL PRIMARY KEY CHECK (id = 1),
  config LONGTEXT NOT NULL,
  updated_at VARCHAR(40) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS probe_first_answered (
  cluster_id VARCHAR(128) NOT NULL,
  host VARCHAR(253) NOT NULL,
  answered_at VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, host)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS probe_first_opened (
  cluster_id VARCHAR(128) NOT NULL,
  host VARCHAR(253) NOT NULL,
  opened_at VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, host)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS probe_outside_confirmed (
  cluster_id VARCHAR(128) NOT NULL,
  host VARCHAR(253) NOT NULL,
  confirmed_by LONGTEXT NOT NULL,
  confirmed_at VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, host)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS probe_targets (
  cluster_id VARCHAR(128) NOT NULL,
  host VARCHAR(253) NOT NULL,
  path LONGTEXT NOT NULL,
  expect VARCHAR(128) NOT NULL DEFAULT '2xx',
  interval_s BIGINT NOT NULL DEFAULT 30,
  fail_after BIGINT NOT NULL DEFAULT 3,
  updated_by LONGTEXT NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, host)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS profiles (
  id VARCHAR(128) NOT NULL PRIMARY KEY,
  cluster_id VARCHAR(128) NOT NULL,
  namespace VARCHAR(253) NOT NULL,
  service VARCHAR(255) NOT NULL,
  pod LONGTEXT NOT NULL,
  kind VARCHAR(128) NOT NULL,
  seconds BIGINT NOT NULL,
  requested_by VARCHAR(255) NOT NULL,
  captured_at VARCHAR(40) NOT NULL,
  tree_gz LONGBLOB NOT NULL,
  top_json LONGTEXT NOT NULL,
  size_bytes BIGINT NOT NULL,
  environment LONGTEXT,
  KEY idx_profiles_requested_by (requested_by, captured_at),
  KEY idx_profiles_service (cluster_id, namespace, service, captured_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS service_colors (
  cluster_id VARCHAR(128) NOT NULL,
  app VARCHAR(255) NOT NULL,
  service VARCHAR(255) NOT NULL,
  color BIGINT NOT NULL CHECK (color BETWEEN 0 AND 7),
  last_seen VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, app, service)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS settings (
  `key` VARCHAR(255) NOT NULL PRIMARY KEY,
  value LONGTEXT,
  description LONGTEXT,
  updated_at VARCHAR(40) NOT NULL,
  updated_by BIGINT
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS slo_route_mapping (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  cluster_id VARCHAR(128) NOT NULL,
  domain VARCHAR(253) NOT NULL,
  path_prefix VARCHAR(2048) NOT NULL DEFAULT '/',
  ingress_name LONGTEXT NOT NULL,
  namespace LONGTEXT NOT NULL,
  tls BIGINT NOT NULL DEFAULT 1,
  service_key VARCHAR(200) NOT NULL,
  service_name LONGTEXT NOT NULL,
  service_port BIGINT NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  path_hash CHAR(64) AS (SHA2(path_prefix, 256)) VIRTUAL,
  UNIQUE KEY uq_slo_route_mapping (cluster_id, domain, path_hash, service_key),
  KEY idx_route_mapping_domain (cluster_id, domain),
  KEY idx_route_mapping_service (cluster_id, service_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS slo_targets (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  cluster_id VARCHAR(128) NOT NULL,
  host VARCHAR(253) NOT NULL,
  ingress_name LONGTEXT NOT NULL,
  ingress_class LONGTEXT NOT NULL,
  namespace LONGTEXT NOT NULL,
  tls BIGINT NOT NULL DEFAULT 1,
  window_days BIGINT NOT NULL DEFAULT 7,
  availability_target DOUBLE NOT NULL DEFAULT 99.00,
  p95_latency_target BIGINT NOT NULL DEFAULT 300,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  UNIQUE KEY uq_slo_targets (cluster_id, host),
  KEY idx_slo_targets_cluster (cluster_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS traced_service_workloads (
  cluster_id VARCHAR(128) NOT NULL,
  namespace VARCHAR(255) NOT NULL,
  service VARCHAR(255) NOT NULL,
  environment VARCHAR(128) NOT NULL DEFAULT '',
  k8s_namespace VARCHAR(63) NOT NULL DEFAULT '',
  deployment LONGTEXT NOT NULL,
  last_seen VARCHAR(40) NOT NULL,
  confirmed_at VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, namespace, service, environment)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS user_identities (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  user_id BIGINT NOT NULL,
  issuer VARCHAR(512) NOT NULL,
  subject VARCHAR(255) NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  email LONGTEXT,
  UNIQUE KEY uq_user_identities (issuer, subject),
  KEY idx_user_identities_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS users (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  kind VARCHAR(128) NOT NULL CHECK (kind IN ('local', 'social', 'service')),
  username VARCHAR(255) UNIQUE,
  password_hash LONGTEXT NOT NULL,
  display_name LONGTEXT,
  email VARCHAR(320),
  email_verified BIGINT NOT NULL DEFAULT 0 CHECK (email_verified IN (0, 1)),
  upstream LONGTEXT,
  upstream_email LONGTEXT,
  upstream_email_verified BIGINT NOT NULL DEFAULT 0 CHECK (upstream_email_verified IN (0, 1)),
  avatar_url LONGTEXT,
  internal_id VARCHAR(255) UNIQUE,
  role BIGINT DEFAULT 0,
  status BIGINT NOT NULL DEFAULT 1 CHECK (status IN (0, 1)),
  registered_at VARCHAR(40),
  added_by_id BIGINT,
  added_by LONGTEXT,
  created_at VARCHAR(40) NOT NULL,
  updated_at VARCHAR(40) NOT NULL,
  last_login_at VARCHAR(40),
  last_login_ip VARCHAR(128),
  member_email VARCHAR(320) AS (CASE WHEN kind IN ('local', 'social') THEN email END) VIRTUAL,
  CHECK (kind = 'social' OR internal_id IS NULL),
  CHECK (kind = 'social' OR username IS NOT NULL OR (kind = 'local' AND email IS NOT NULL)),
  UNIQUE KEY users_member_email (member_email)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS workload_images (
  cluster_id VARCHAR(128) NOT NULL,
  entity_key VARCHAR(512) NOT NULL,
  images LONGTEXT NOT NULL,
  seen_at VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, entity_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS workload_revisions (
  cluster_id VARCHAR(128) NOT NULL,
  k8s_namespace VARCHAR(63) NOT NULL,
  kind VARCHAR(64) NOT NULL,
  workload VARCHAR(253) NOT NULL,
  container VARCHAR(63) NOT NULL,
  digest VARCHAR(128) NOT NULL,
  image_ref LONGTEXT NOT NULL,
  first_seen VARCHAR(40) NOT NULL,
  last_seen VARCHAR(40) NOT NULL,
  PRIMARY KEY (cluster_id, k8s_namespace, kind, workload, container, digest),
  KEY ix_workload_revisions_last_seen (last_seen)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

-- 同一件事一次只许一个人做：一件事一行，开事务的先改它那一行
CREATE TABLE IF NOT EXISTS write_turns (
  what VARCHAR(64) NOT NULL PRIMARY KEY,
  taken BIGINT NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS pending_recurrences (
  incident_id VARCHAR(128) NOT NULL,
  recurred_at VARCHAR(40) NOT NULL,
  state VARCHAR(128) NOT NULL,
  event_type VARCHAR(128) NOT NULL,
  entity_key LONGTEXT NOT NULL,
  detail LONGTEXT NOT NULL,
  journaled_at VARCHAR(40) NOT NULL,
  recorded BIGINT NOT NULL AUTO_INCREMENT,
  PRIMARY KEY (incident_id, recurred_at),
  UNIQUE KEY uq_pending_recurrences_recorded (recorded)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS aiops_incident_entities (
  incident_id VARCHAR(128) NOT NULL,
  entity_key VARCHAR(512) NOT NULL,
  entity_type VARCHAR(128) NOT NULL,
  r_local DOUBLE NOT NULL DEFAULT 0,
  r_final DOUBLE NOT NULL DEFAULT 0,
  role VARCHAR(128) NOT NULL DEFAULT 'affected',
  PRIMARY KEY (incident_id, entity_key),
  FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE,
  KEY idx_aiops_incident_entities_entity (entity_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS aiops_incident_impact_checks (
  incident_id VARCHAR(128) NOT NULL,
  source VARCHAR(64) NOT NULL,
  checked_at VARCHAR(40) NOT NULL,
  PRIMARY KEY (incident_id, source),
  FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS aiops_incident_impacts (
  incident_id VARCHAR(128) NOT NULL,
  entity_key VARCHAR(512) NOT NULL,
  cluster_id VARCHAR(128) NOT NULL,
  kind VARCHAR(128) NOT NULL,
  via VARCHAR(128) NOT NULL DEFAULT '',
  edge VARCHAR(128) NOT NULL DEFAULT '',
  source VARCHAR(128) NOT NULL,
  first_seen VARCHAR(40) NOT NULL,
  last_seen VARCHAR(40) NOT NULL,
  failed_calls BIGINT NOT NULL DEFAULT 0,
  peak_error_pct DOUBLE,
  PRIMARY KEY (incident_id, entity_key),
  FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE,
  KEY idx_aiops_incident_impacts_cluster (cluster_id, entity_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS aiops_incident_k8s_events (
  incident_id VARCHAR(128) NOT NULL,
  involved_kind VARCHAR(63) NOT NULL,
  namespace VARCHAR(63) NOT NULL DEFAULT '',
  name VARCHAR(253) NOT NULL,
  type VARCHAR(128) NOT NULL DEFAULT '',
  reason VARCHAR(128) NOT NULL DEFAULT '',
  message LONGTEXT NOT NULL,
  message_hash VARCHAR(64) NOT NULL,
  first_at VARCHAR(40) NOT NULL,
  last_at VARCHAR(40) NOT NULL,
  count BIGINT NOT NULL DEFAULT 0,
  PRIMARY KEY (incident_id, involved_kind, namespace, name, reason, message_hash),
  FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS aiops_incident_links (
  incident_id VARCHAR(128) NOT NULL PRIMARY KEY,
  cluster_id VARCHAR(128) NOT NULL,
  root_incident_id VARCHAR(128) NOT NULL,
  path LONGTEXT NOT NULL DEFAULT (JSON_ARRAY()),
  linked_at VARCHAR(40) NOT NULL,
  unlinked_at VARCHAR(40),
  FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE,
  KEY idx_aiops_incident_links_active (cluster_id, unlinked_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS aiops_incident_recoveries (
  incident_id VARCHAR(128) NOT NULL PRIMARY KEY,
  at VARCHAR(40) NOT NULL,
  basis LONGTEXT NOT NULL,
  FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS aiops_incident_signals (
  incident_id VARCHAR(128) NOT NULL,
  entity_key VARCHAR(512) NOT NULL,
  metric VARCHAR(128) NOT NULL,
  first_seen VARCHAR(40) NOT NULL,
  last_seen VARCHAR(40) NOT NULL,
  hits BIGINT NOT NULL DEFAULT 1,
  max_score DOUBLE NOT NULL DEFAULT 0,
  detail LONGTEXT NOT NULL,
  reason LONGTEXT NOT NULL,
  model_detail LONGTEXT NOT NULL,
  usual LONGTEXT NOT NULL,
  memory LONGTEXT NOT NULL,
  PRIMARY KEY (incident_id, entity_key, metric),
  FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS aiops_incident_timeline (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  incident_id VARCHAR(128) NOT NULL,
  timestamp VARCHAR(40) NOT NULL,
  event_type VARCHAR(128) NOT NULL,
  entity_key LONGTEXT,
  detail LONGTEXT,
  model_detail LONGTEXT NOT NULL,
  FOREIGN KEY (incident_id) REFERENCES aiops_incidents(id) ON DELETE CASCADE,
  KEY idx_aiops_incident_timeline_inc (incident_id, timestamp)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS api_tokens (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  user_id BIGINT NOT NULL,
  name LONGTEXT NOT NULL,
  token_hash VARCHAR(128) NOT NULL UNIQUE,
  token_prefix VARCHAR(128) NOT NULL,
  expires_at VARCHAR(40),
  last_used_at VARCHAR(40),
  created_by LONGTEXT NOT NULL,
  created_at VARCHAR(40) NOT NULL,
  revoked_at VARCHAR(40),
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
  KEY idx_api_tokens_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS auth_sessions (
  id VARCHAR(128) NOT NULL PRIMARY KEY,
  user_id BIGINT NOT NULL,
  method VARCHAR(128) NOT NULL CHECK (method IN ('password', 'oidc')),
  created_at VARCHAR(40) NOT NULL,
  last_used_at VARCHAR(40) NOT NULL,
  idle_expires_at VARCHAR(40) NOT NULL,
  expires_at VARCHAR(40) NOT NULL,
  revoked_at VARCHAR(40),
  revoke_reason VARCHAR(128) NOT NULL DEFAULT '',
  authenticated_at VARCHAR(40),
  upstream LONGTEXT,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
  KEY idx_auth_sessions_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS environment_dismissals (
  user_id BIGINT NOT NULL,
  cluster_id VARCHAR(128) NOT NULL,
  item VARCHAR(255) NOT NULL,
  dismissed_at VARCHAR(40) NOT NULL,
  FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (user_id, cluster_id, item)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS machine_items (
  machine_id VARCHAR(64) NOT NULL,
  kind VARCHAR(32) NOT NULL,
  name VARCHAR(400) NOT NULL,
  owner VARCHAR(255) NOT NULL,
  quiet BIGINT NOT NULL DEFAULT 0 CHECK (quiet IN (0, 1)),
  seen_at VARCHAR(40) NOT NULL,
  state VARCHAR(128) NOT NULL DEFAULT '{}',
  FOREIGN KEY (machine_id) REFERENCES machines(id) ON DELETE CASCADE,
  PRIMARY KEY (machine_id, kind, name, owner)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS machine_silences (
  id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
  machine_id VARCHAR(64) NOT NULL,
  lead_id VARCHAR(64) NOT NULL,
  started_at VARCHAR(40) NOT NULL,
  ended_at VARCHAR(40),
  open_machine_id VARCHAR(64) AS (CASE WHEN ended_at IS NULL THEN machine_id END) VIRTUAL,
  FOREIGN KEY (machine_id) REFERENCES machines(id) ON DELETE CASCADE,
  FOREIGN KEY (lead_id) REFERENCES machines(id) ON DELETE CASCADE,
  KEY machine_silences_machine (machine_id, started_at),
  UNIQUE KEY machine_silences_open (open_machine_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin /*T![auto_id_cache] AUTO_ID_CACHE 1 */;

CREATE TABLE IF NOT EXISTS machine_updates (
  machine_id VARCHAR(64) NOT NULL PRIMARY KEY,
  id VARCHAR(128) NOT NULL,
  version VARCHAR(128) NOT NULL,
  from_version VARCHAR(128) NOT NULL,
  asked_by LONGTEXT NOT NULL,
  asked_at VARCHAR(40) NOT NULL,
  phase VARCHAR(128) NOT NULL,
  phase_at VARCHAR(40) NOT NULL,
  reason LONGTEXT NOT NULL,
  FOREIGN KEY (machine_id) REFERENCES machines(id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;

CREATE TABLE IF NOT EXISTS auth_refresh_tokens (
  token_hash VARCHAR(128) NOT NULL PRIMARY KEY,
  session_id VARCHAR(128) NOT NULL,
  parent_hash VARCHAR(128) NOT NULL DEFAULT '',
  issued_at VARCHAR(40) NOT NULL,
  used_at VARCHAR(40),
  FOREIGN KEY (session_id) REFERENCES auth_sessions(id) ON DELETE CASCADE,
  KEY idx_auth_refresh_tokens_session (session_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_bin;
