// SQLite NotifyDeliveryDialect 实现
package sqlite

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyDeliveryDialect struct{}

const notifyDeliveryColumns = `id, batch_id, fingerprint, alert_title, title_code, title_params, what, receiver_id, receiver_name, receiver_type,
	kind, status, attempts, last_error, error_kind, incident_id, reoccurrences, next_attempt_at, created_at, updated_at`

func (d *notifyDeliveryDialect) Insert(delivery *database.NotifyDelivery) (string, []any) {
	query := `INSERT INTO notify_deliveries (batch_id, fingerprint, alert_title, title_code, title_params, what, receiver_id, receiver_name, receiver_type,
		kind, status, attempts, last_error, error_kind, incident_id, reoccurrences, next_attempt_at, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	params, _ := json.Marshal(delivery.TitleParams) // map[string]string 编码不会失败；nil 编成 null，读回时当空
	return query, []any{
		delivery.BatchID, delivery.Fingerprint, delivery.AlertTitle, delivery.TitleCode, string(params), delivery.What,
		delivery.ReceiverID, delivery.ReceiverName, delivery.ReceiverType,
		delivery.Kind, delivery.Status, delivery.Attempts, delivery.LastError, delivery.ErrorKind, delivery.IncidentID, delivery.Reoccurrences,
		portable.NullableStamp(delivery.NextAttemptAt), portable.UTCStamp(delivery.CreatedAt), portable.UTCStamp(delivery.UpdatedAt),
	}
}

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

func (d *notifyDeliveryDialect) SelectMessage(id int64) (string, []any) {
	return "SELECT message_subject, message_body, message_format FROM notify_deliveries WHERE id = ?", []any{id}
}

func (d *notifyDeliveryDialect) SelectUnfinished() (string, []any) {
	return "SELECT " + notifyDeliveryColumns + " FROM notify_deliveries WHERE status IN (?, ?) ORDER BY id",
		[]any{database.NotifyDeliveryPending, database.NotifyDeliveryFailed}
}

func (d *notifyDeliveryDialect) List(opts database.NotifyDeliveryQueryOpts) (string, []any) {
	where, args := notifyDeliveryWhere(opts)
	page, pageArgs := pageClause(opts.Limit, opts.Offset)
	return "SELECT " + notifyDeliveryColumns + " FROM notify_deliveries" + where + " ORDER BY created_at DESC, id DESC" + page,
		append(args, pageArgs...)
}

func (d *notifyDeliveryDialect) Count(opts database.NotifyDeliveryQueryOpts) (string, []any) {
	where, args := notifyDeliveryWhere(opts)
	return "SELECT COUNT(*) FROM notify_deliveries" + where, args
}

func notifyDeliveryWhere(opts database.NotifyDeliveryQueryOpts) (string, []any) {
	var conditions []string
	var args []any
	if opts.Fingerprint != "" {
		conditions = append(conditions, "fingerprint = ?")
		args = append(args, opts.Fingerprint)
	}
	if opts.Status != "" {
		conditions = append(conditions, "status = ?")
		args = append(args, opts.Status)
	}
	if len(conditions) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func (d *notifyDeliveryDialect) DeleteBefore(before time.Time) (string, []any) {
	return "DELETE FROM notify_deliveries WHERE created_at < ?", []any{portable.UTCStamp(before)}
}

func (d *notifyDeliveryDialect) LatestByReceiver() (string, []any) {
	return "SELECT " + notifyDeliveryColumns + " FROM notify_deliveries WHERE id IN (" +
		"SELECT MAX(id) FROM notify_deliveries WHERE receiver_id != 0 GROUP BY receiver_id)", nil
}

func (d *notifyDeliveryDialect) ScanRow(rows *sql.Rows) (*database.NotifyDelivery, error) {
	delivery := &database.NotifyDelivery{}
	var nextAttemptAt sql.NullString
	var createdAt, updatedAt, titleParams string
	err := rows.Scan(&delivery.ID, &delivery.BatchID, &delivery.Fingerprint, &delivery.AlertTitle, &delivery.TitleCode, &titleParams, &delivery.What,
		&delivery.ReceiverID, &delivery.ReceiverName, &delivery.ReceiverType,
		&delivery.Kind, &delivery.Status, &delivery.Attempts, &delivery.LastError, &delivery.ErrorKind, &delivery.IncidentID, &delivery.Reoccurrences,
		&nextAttemptAt, &createdAt, &updatedAt)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(titleParams), &delivery.TitleParams); err != nil {
		return nil, fmt.Errorf("送达记录 %d 的标题参数: %w", delivery.ID, err)
	}
	if delivery.TitleParams == nil {
		delivery.TitleParams = map[string]string{}
	}
	delivery.NextAttemptAt = portable.ParseNullableStamp(nextAttemptAt)
	delivery.CreatedAt = portable.ParseStamp(createdAt)
	delivery.UpdatedAt = portable.ParseStamp(updatedAt)
	return delivery, nil
}

var _ database.NotifyDeliveryDialect = (*notifyDeliveryDialect)(nil)
