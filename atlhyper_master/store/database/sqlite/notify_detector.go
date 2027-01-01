package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyDetectorDialect struct{}

func (d *Dialect) NotifyDetector() database.NotifyDetectorDialect { return &notifyDetectorDialect{} }

func (d *notifyDetectorDialect) SelectAll() (string, []any) {
	return `SELECT key, enabled FROM notify_detectors`, nil
}

func (d *notifyDetectorDialect) Upsert(key string, enabled bool, at time.Time) (string, []any) {
	return `INSERT INTO notify_detectors (key, enabled, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET enabled = excluded.enabled, updated_at = excluded.updated_at`,
		[]any{key, portable.BoolToInt(enabled), portable.UTCStamp(at)}
}

var _ database.NotifyDetectorDialect = (*notifyDetectorDialect)(nil)
