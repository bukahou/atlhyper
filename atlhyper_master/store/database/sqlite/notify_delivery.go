// SQLite NotifyDeliveryDialect 实现
package sqlite

import (
	"strings"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyDeliveryDialect struct{ portable.NotifyDeliveryDialect }

func (d *notifyDeliveryDialect) UpdateBatch(batchID string, fingerprints []string, result database.NotifyDeliveryResult) (string, []any) {
	args := []any{result.Status, result.Attempts, result.LastError, result.ErrorKind, portable.NullableStamp(result.NextAttemptAt), portable.UTCStamp(result.UpdatedAt)}
	message := ""
	if m := result.Message; m != nil {
		message = ", message_subject = ?, message_body = ?, message_format = ?"
		args = append(args, m.Subject, m.Body, m.Format)
	}
	args = append(args, batchID)
	for _, f := range fingerprints {
		args = append(args, f)
	}
	return `UPDATE notify_deliveries SET status = ?, attempts = ?, last_error = ?, error_kind = ?, next_attempt_at = ?, updated_at = ?` + message +
		` WHERE batch_id = ? AND fingerprint IN (` + strings.TrimSuffix(strings.Repeat("?,", len(fingerprints)), ",") + `)`, args
}

var _ database.NotifyDeliveryDialect = (*notifyDeliveryDialect)(nil)
