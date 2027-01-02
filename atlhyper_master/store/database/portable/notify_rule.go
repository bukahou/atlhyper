// NotifyRuleDialect 里写法通用的语句
package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// NotifyRuleDialect 写法通用的语句。取最大的位置与写在一句里的那条（Insert）各种数据库自己写
type NotifyRuleDialect struct{}

const notifyRuleColumns = `id, name, position, enabled, cluster_ids, sources, min_severity, receiver_ids,
	group_wait_seconds, group_interval_seconds, repeat_interval_seconds, created_at, updated_at`

func (d *NotifyRuleDialect) Update(rule *database.NotifyRule, now time.Time) (string, []any) {
	query := `UPDATE notify_rules SET name = ?, enabled = ?, cluster_ids = ?, sources = ?, min_severity = ?, receiver_ids = ?,
		group_wait_seconds = ?, group_interval_seconds = ?, repeat_interval_seconds = ?, updated_at = ? WHERE id = ?`
	return query, append([]any{rule.Name}, append(NotifyRuleValues(rule), UTCStamp(now), rule.ID)...)
}

// NotifyRuleValues 插入与更新共用的那一段列值：enabled … repeat_interval_seconds
func NotifyRuleValues(rule *database.NotifyRule) []any {
	clusterIDs, sources, receiverIDs := rule.ClusterIDs, rule.Sources, rule.ReceiverIDs
	if clusterIDs == nil {
		clusterIDs = []string{}
	}
	if sources == nil {
		sources = []string{}
	}
	if receiverIDs == nil {
		receiverIDs = []int64{}
	}
	return []any{
		BoolToInt(rule.Enabled), EncodeJSON(clusterIDs), EncodeJSON(sources), rule.MinSeverity, EncodeJSON(receiverIDs),
		nullableInt(rule.GroupWaitSeconds), nullableInt(rule.GroupIntervalSeconds), nullableInt(rule.RepeatIntervalSeconds),
	}
}

func (d *NotifyRuleDialect) UpdatePosition(id int64, position int) (string, []any) {
	return "UPDATE notify_rules SET position = ? WHERE id = ?", []any{position, id}
}

func (d *NotifyRuleDialect) Delete(id int64) (string, []any) {
	return "DELETE FROM notify_rules WHERE id = ?", []any{id}
}

func (d *NotifyRuleDialect) SelectByID(id int64) (string, []any) {
	return "SELECT " + notifyRuleColumns + " FROM notify_rules WHERE id = ?", []any{id}
}

func (d *NotifyRuleDialect) SelectAll() (string, []any) {
	return "SELECT " + notifyRuleColumns + " FROM notify_rules ORDER BY position, id", nil
}

func (d *NotifyRuleDialect) SelectIDs() (string, []any) {
	return "SELECT id FROM notify_rules", nil
}

func (d *NotifyRuleDialect) ScanRow(rows *sql.Rows) (*database.NotifyRule, error) {
	rule := &database.NotifyRule{}
	var enabled int
	var clusterIDs, sources, receiverIDs, createdAt, updatedAt string
	var groupWait, groupInterval, repeatInterval sql.NullInt64
	err := rows.Scan(&rule.ID, &rule.Name, &rule.Position, &enabled, &clusterIDs, &sources, &rule.MinSeverity, &receiverIDs,
		&groupWait, &groupInterval, &repeatInterval, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	rule.Enabled = enabled == 1
	var clustersOK, sourcesOK, receiversOK bool
	rule.ClusterIDs, clustersOK = listColumn[string](jsonColumn{"notify_rules", rule.ID, "cluster_ids"}, clusterIDs)
	rule.Sources, sourcesOK = listColumn[string](jsonColumn{"notify_rules", rule.ID, "sources"}, sources)
	rule.ReceiverIDs, receiversOK = listColumn[int64](jsonColumn{"notify_rules", rule.ID, "receiver_ids"}, receiverIDs)
	rule.Unreadable = !clustersOK || !sourcesOK || !receiversOK
	rule.GroupWaitSeconds = parseNullableInt(groupWait)
	rule.GroupIntervalSeconds = parseNullableInt(groupInterval)
	rule.RepeatIntervalSeconds = parseNullableInt(repeatInterval)
	rule.CreatedAt = ParseStamp(createdAt)
	rule.UpdatedAt = ParseStamp(updatedAt)
	return rule, nil
}
