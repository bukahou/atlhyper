// NotifyPolicyDialect 里写法通用的语句（单行表，id 恒为 1）
package portable

import (
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

type NotifyPolicyDialect struct{}

const NotifyPolicyColumns = `incident_alerts_enabled, min_severity, notify_resolved, warning_flap_threshold,
	group_wait_seconds, group_interval_seconds, repeat_interval_seconds,
	default_receiver_ids, reoccur_window_seconds, reoccur_settle_seconds, reoccur_notice_interval_seconds, updated_at`

func (d *NotifyPolicyDialect) Select() (string, []any) {
	return "SELECT " + NotifyPolicyColumns + " FROM notify_policy WHERE id = 1", nil
}

func (d *NotifyPolicyDialect) ScanRow(rows *sql.Rows) (*database.NotifyPolicy, error) {
	policy := &database.NotifyPolicy{}
	var incidentEnabled, notifyResolved int
	var receiverIDs, updatedAt string
	err := rows.Scan(&incidentEnabled, &policy.MinSeverity, &notifyResolved, &policy.WarningFlapThreshold,
		&policy.GroupWaitSeconds, &policy.GroupIntervalSeconds, &policy.RepeatIntervalSeconds,
		&receiverIDs, &policy.ReoccurWindowSeconds, &policy.ReoccurSettleSeconds, &policy.ReoccurNoticeIntervalSeconds, &updatedAt)
	if err != nil {
		return nil, err
	}
	policy.IncidentAlertsEnabled = incidentEnabled == 1
	policy.NotifyResolved = notifyResolved == 1
	// 读不出来时照空的算：发给全部接收人，不会漏掉通知
	policy.DefaultReceiverIDs, _ = listColumn[int64](jsonColumn{"notify_policy", 1, "default_receiver_ids"}, receiverIDs)
	policy.UpdatedAt = ParseStamp(updatedAt)
	return policy, nil
}
