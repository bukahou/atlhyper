// atlhyper_master_v2/aiops/incident/k8s_events.go
// 一起事件进行期间记下的成员 K8s 事件：落库（经写入队列）与读出
package incident

import (
	"context"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// ApplyK8sEvents 记下的 K8s 事件落库（经写入队列，排在建事件那一行之后；失败会重试）。每起最多 aiops.IncidentK8sEventsMax 行
func (s *Store) ApplyK8sEvents(ctx context.Context, rows []*database.AIOpsIncidentK8sEvent) {
	writes := make([]pendingWrite, 0, len(rows))
	for _, row := range rows {
		row := row
		writes = append(writes, pendingWrite{"记下事件 " + row.IncidentID + " 成员的 K8s 事件 " + row.Reason, func(ctx context.Context) error {
			return s.repo.UpsertK8sEvent(ctx, row, aiops.IncidentK8sEventsMax)
		}})
	}
	if len(writes) > 0 {
		s.submit(ctx, writes...)
	}
}

// IncidentK8sEvents 一起事件记下的 K8s 事件（最近的在前）；读不到时为空（只留日志）
func (s *Store) IncidentK8sEvents(ctx context.Context, incidentID string) []aiops.IncidentK8sEvent {
	rows, err := s.repo.ListK8sEvents(ctx, incidentID)
	if err != nil {
		log.Warn("读记下的 K8s 事件失败", "id", incidentID, "err", err)
	}
	out := make([]aiops.IncidentK8sEvent, 0, len(rows))
	for _, r := range rows {
		out = append(out, aiops.IncidentK8sEvent{
			InvolvedKind: r.InvolvedKind, Namespace: r.Namespace, Name: r.Name, Type: r.Type, Reason: r.Reason, Message: r.Message,
			FirstAt: r.FirstAt, LastAt: r.LastAt, Count: r.Count,
		})
	}
	return out
}
