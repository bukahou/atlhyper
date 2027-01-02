package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyRuleDialect struct{ portable.NotifyRuleDialect }

// NotifyRule 见 database.Dialect
func (d *Dialect) NotifyRule() database.NotifyRuleDialect { return &notifyRuleDialect{} }

// Insert 排在最后：取最大的位置与写在一句里
func (d *notifyRuleDialect) Insert(rule *database.NotifyRule, now time.Time) (string, []any) {
	stamp := portable.UTCStamp(now)
	query := `INSERT INTO notify_rules (name, position, enabled, cluster_ids, sources, min_severity, receiver_ids,
		group_wait_seconds, group_interval_seconds, repeat_interval_seconds, created_at, updated_at)
		SELECT ?, COALESCE(MAX(position), 0) + 1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM notify_rules`
	return query, append([]any{rule.Name}, append(portable.NotifyRuleValues(rule), stamp, stamp)...)
}

var _ database.NotifyRuleDialect = (*notifyRuleDialect)(nil)
