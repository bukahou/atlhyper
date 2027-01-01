// SQLite NotifyPolicyDialect 实现（单行表，id 恒为 1）
package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyPolicyDialect struct{ portable.NotifyPolicyDialect }

func (d *notifyPolicyDialect) Upsert(policy *database.NotifyPolicy, now time.Time) (string, []any) {
	query := `INSERT INTO notify_policy (id, ` + portable.NotifyPolicyColumns + `)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			incident_alerts_enabled = excluded.incident_alerts_enabled,
			min_severity = excluded.min_severity,
			notify_resolved = excluded.notify_resolved,
			warning_flap_threshold = excluded.warning_flap_threshold,
			group_wait_seconds = excluded.group_wait_seconds,
			group_interval_seconds = excluded.group_interval_seconds,
			repeat_interval_seconds = excluded.repeat_interval_seconds,
			default_receiver_ids = excluded.default_receiver_ids,
			reoccur_window_seconds = excluded.reoccur_window_seconds,
			reoccur_settle_seconds = excluded.reoccur_settle_seconds,
			reoccur_notice_interval_seconds = excluded.reoccur_notice_interval_seconds,
			updated_at = excluded.updated_at`
	receiverIDs := policy.DefaultReceiverIDs
	if receiverIDs == nil {
		receiverIDs = []int64{}
	}
	return query, []any{
		portable.BoolToInt(policy.IncidentAlertsEnabled), policy.MinSeverity, portable.BoolToInt(policy.NotifyResolved),
		policy.WarningFlapThreshold, policy.GroupWaitSeconds, policy.GroupIntervalSeconds,
		policy.RepeatIntervalSeconds,
		portable.EncodeJSON(receiverIDs), policy.ReoccurWindowSeconds, policy.ReoccurSettleSeconds, policy.ReoccurNoticeIntervalSeconds, portable.UTCStamp(now),
	}
}

var _ database.NotifyPolicyDialect = (*notifyPolicyDialect)(nil)
