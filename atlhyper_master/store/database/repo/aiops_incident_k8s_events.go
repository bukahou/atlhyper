package repo

import (
	"context"

	"AtlHyper/atlhyper_master/store/database"
)

// UpsertK8sEvent 记一条事件成员的 K8s 事件（到 limit 行后只更新已有的）
func (r *aiopsIncidentRepo) UpsertK8sEvent(ctx context.Context, ev *database.AIOpsIncidentK8sEvent, limit int) error {
	query, args := r.dialect.UpsertK8sEvent(ev, limit)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// ListK8sEvents 一起事件记下的 K8s 事件
func (r *aiopsIncidentRepo) ListK8sEvents(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentK8sEvent, error) {
	query, args := r.dialect.SelectK8sEvents(incidentID)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []*database.AIOpsIncidentK8sEvent{}
	for rows.Next() {
		ev, err := r.dialect.ScanK8sEvent(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, ev)
	}
	return result, rows.Err()
}
