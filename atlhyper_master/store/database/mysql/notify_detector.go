package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyDetectorDialect struct{}

func (d *Dialect) NotifyDetector() database.NotifyDetectorDialect { return &notifyDetectorDialect{} }

func (d *notifyDetectorDialect) SelectAll() (string, []any) {
	return `SELECT ` + keyColumn + `, enabled FROM notify_detectors`, nil
}

func (d *notifyDetectorDialect) Upsert(key string, enabled bool, at time.Time) (string, []any) {
	return `INSERT INTO notify_detectors (` + keyColumn + `, enabled, updated_at) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE enabled = VALUES(enabled), updated_at = VALUES(updated_at)`,
		[]any{key, portable.BoolToInt(enabled), portable.UTCStamp(at)}
}

var _ database.NotifyDetectorDialect = (*notifyDetectorDialect)(nil)
