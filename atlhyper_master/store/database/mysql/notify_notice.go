package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type notifyNoticeDialect struct{ portable.NotifyNoticeDialect }

func (d *Dialect) NotifyNotice() database.NotifyNoticeDialect { return &notifyNoticeDialect{} }

// SelectUndelivered 送达记录的指纹是「notice:编号」（alert.NoticeFingerprint）
func (d *notifyNoticeDialect) SelectUndelivered(kind string) (string, []any) {
	return `SELECT ` + portable.NotifyNoticeColumns + ` FROM notify_notices n WHERE kind = ?
		AND NOT EXISTS (SELECT 1 FROM notify_deliveries d WHERE d.fingerprint = CONCAT('notice:', n.id)) ORDER BY created_at, id`, []any{kind}
}

var _ database.NotifyNoticeDialect = (*notifyNoticeDialect)(nil)
