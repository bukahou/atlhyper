// MySQL NotifyPolicyDialect 实现（单行表，id 恒为 1）
package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyPolicyDialect struct{ portable.NotifyPolicyDialect }

func (d *notifyPolicyDialect) Upsert(policy *database.NotifyPolicy, now time.Time) (string, []any) {
	query := `INSERT INTO notify_policy (id, ` + portable.NotifyPolicyColumns + `)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			incident_alerts_enabled = VALUES(incident_alerts_enabled),
			min_severity = VALUES(min_severity),
			notify_resolved = VALUES(notify_resolved),
			warning_flap_threshold = VALUES(warning_flap_threshold),
			group_wait_seconds = VALUES(group_wait_seconds),
			group_interval_seconds = VALUES(group_interval_seconds),
			repeat_interval_seconds = VALUES(repeat_interval_seconds),
			default_receiver_ids = VALUES(default_receiver_ids),
			reoccur_window_seconds = VALUES(reoccur_window_seconds),
			reoccur_settle_seconds = VALUES(reoccur_settle_seconds),
			reoccur_notice_interval_seconds = VALUES(reoccur_notice_interval_seconds),
			updated_at = VALUES(updated_at)`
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
