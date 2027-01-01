// NotifyReceiverDialect 里写法通用的语句。config 列是密文，本层不接触明文配置
package portable

import (
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type NotifyReceiverDialect struct{}

const notifyReceiverColumns = "id, name, type, enabled, config, created_at, updated_at"

func (d *NotifyReceiverDialect) Insert(receiver *database.NotifyReceiver, encryptedConfig string, now time.Time) (string, []any) {
	stamp := UTCStamp(now)
	return `INSERT INTO notify_receivers (name, type, enabled, config, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		[]any{receiver.Name, receiver.Type, BoolToInt(receiver.Enabled), encryptedConfig, stamp, stamp}
}

func (d *NotifyReceiverDialect) Update(receiver *database.NotifyReceiver, encryptedConfig string, now time.Time) (string, []any) {
	return `UPDATE notify_receivers SET name = ?, type = ?, enabled = ?, config = ?, updated_at = ? WHERE id = ?`,
		[]any{receiver.Name, receiver.Type, BoolToInt(receiver.Enabled), encryptedConfig, UTCStamp(now), receiver.ID}
}

func (d *NotifyReceiverDialect) Delete(id int64) (string, []any) {
	return "DELETE FROM notify_receivers WHERE id = ?", []any{id}
}

func (d *NotifyReceiverDialect) SelectByID(id int64) (string, []any) {
	return "SELECT " + notifyReceiverColumns + " FROM notify_receivers WHERE id = ?", []any{id}
}

func (d *NotifyReceiverDialect) SelectAll() (string, []any) {
	return "SELECT " + notifyReceiverColumns + " FROM notify_receivers ORDER BY id", nil
}

func (d *NotifyReceiverDialect) ScanRow(rows *sql.Rows) (*database.NotifyReceiver, string, error) {
	receiver := &database.NotifyReceiver{}
	var enabled int
	var encryptedConfig, createdAt, updatedAt string
	if err := rows.Scan(&receiver.ID, &receiver.Name, &receiver.Type, &enabled, &encryptedConfig, &createdAt, &updatedAt); err != nil {
		return nil, "", err
	}
	receiver.Enabled = enabled == 1
	receiver.CreatedAt = ParseStamp(createdAt)
	receiver.UpdatedAt = ParseStamp(updatedAt)
	return receiver, encryptedConfig, nil
}
