package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

// UpsertK8sEvent 同一条（对象、原因、消息类别）一行，文字留先记下的那条：首次取早，最近与次数取大（次数是 K8s 记的累计数，不相加），类型取最近写的。
// 这起事件已有 limit 行、且这一条还没有时不插入；已有的照常更新
func (d *aIOpsIncidentDialect) UpsertK8sEvent(ev *database.AIOpsIncidentK8sEvent, limit int) (string, []any) {
	return `INSERT INTO aiops_incident_k8s_events (` + portable.K8sEventCols + `) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM aiops_incident_k8s_events WHERE incident_id = ?) < ?
			OR EXISTS (SELECT 1 FROM aiops_incident_k8s_events WHERE incident_id = ? AND involved_kind = ? AND namespace = ? AND name = ? AND reason = ? AND message_hash = ?)
		ON DUPLICATE KEY UPDATE
			type = VALUES(type),
			first_at = LEAST(first_at, VALUES(first_at)),
			last_at = GREATEST(last_at, VALUES(last_at)),
			count = GREATEST(count, VALUES(count))`,
		[]any{ev.IncidentID, ev.InvolvedKind, ev.Namespace, ev.Name, ev.Type, ev.Reason, ev.Message, ev.MessageHash,
			portable.UTCStamp(ev.FirstAt), portable.UTCStamp(ev.LastAt), ev.Count,
			ev.IncidentID, limit, ev.IncidentID, ev.InvolvedKind, ev.Namespace, ev.Name, ev.Reason, ev.MessageHash}
}
