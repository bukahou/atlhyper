// NotifyDeliveryDialect 里写法通用的语句
package portable

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type NotifyDeliveryDialect struct{}

const notifyDeliveryColumns = `id, batch_id, fingerprint, alert_title, title_code, title_params, what, receiver_id, receiver_name, receiver_type,
	kind, status, attempts, last_error, error_kind, incident_id, reoccurrences, next_attempt_at, created_at, updated_at`

func (d *NotifyDeliveryDialect) Insert(delivery *database.NotifyDelivery) (string, []any) {
	query := `INSERT INTO notify_deliveries (batch_id, fingerprint, alert_title, title_code, title_params, what, receiver_id, receiver_name, receiver_type,
		kind, status, attempts, last_error, error_kind, incident_id, reoccurrences, next_attempt_at, created_at, updated_at, message_subject, message_body)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '')`
	params, _ := json.Marshal(delivery.TitleParams) // map[string]string 编码不会失败；nil 编成 null，读回时当空
	return query, []any{
		delivery.BatchID, delivery.Fingerprint, delivery.AlertTitle, delivery.TitleCode, string(params), delivery.What,
		delivery.ReceiverID, delivery.ReceiverName, delivery.ReceiverType,
		delivery.Kind, delivery.Status, delivery.Attempts, delivery.LastError, delivery.ErrorKind, delivery.IncidentID, delivery.Reoccurrences,
		NullableStamp(delivery.NextAttemptAt), UTCStamp(delivery.CreatedAt), UTCStamp(delivery.UpdatedAt),
	}
}

func (d *NotifyDeliveryDialect) SelectMessage(id int64) (string, []any) {
	return "SELECT message_subject, message_body, message_format FROM notify_deliveries WHERE id = ?", []any{id}
}

func (d *NotifyDeliveryDialect) SelectUnfinished() (string, []any) {
	return "SELECT " + notifyDeliveryColumns + " FROM notify_deliveries WHERE status IN (?, ?) ORDER BY id",
		[]any{database.NotifyDeliveryPending, database.NotifyDeliveryFailed}
}

func (d *NotifyDeliveryDialect) List(opts database.NotifyDeliveryQueryOpts) (string, []any) {
	where, args := notifyDeliveryWhere(opts)
	page, pageArgs := pageClause(opts.Limit, opts.Offset)
	return "SELECT " + notifyDeliveryColumns + " FROM notify_deliveries" + where + " ORDER BY created_at DESC, id DESC" + page,
		append(args, pageArgs...)
}

func (d *NotifyDeliveryDialect) Count(opts database.NotifyDeliveryQueryOpts) (string, []any) {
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

func (d *NotifyDeliveryDialect) DeleteBefore(before time.Time) (string, []any) {
	return "DELETE FROM notify_deliveries WHERE created_at < ?", []any{UTCStamp(before)}
}

func (d *NotifyDeliveryDialect) LatestByReceiver() (string, []any) {
	return "SELECT " + notifyDeliveryColumns + " FROM notify_deliveries WHERE id IN (" +
		"SELECT MAX(id) FROM notify_deliveries WHERE receiver_id != 0 GROUP BY receiver_id)", nil
}

func (d *NotifyDeliveryDialect) ScanRow(rows *sql.Rows) (*database.NotifyDelivery, error) {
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
	delivery.NextAttemptAt = ParseNullableStamp(nextAttemptAt)
	delivery.CreatedAt = ParseStamp(createdAt)
	delivery.UpdatedAt = ParseStamp(updatedAt)
	return delivery, nil
}
