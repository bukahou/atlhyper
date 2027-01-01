// aiops_incident_cogroup.go 同组的事件：写归到哪一组，按组列出。

package repo

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// SetCoGroup 把几起事件记进同一组
func (r *aiopsIncidentRepo) SetCoGroup(ctx context.Context, groupID string, incidentIDs []string) error {
	if len(incidentIDs) == 0 {
		return nil
	}
	query, args := r.dialect.SetCoGroup(groupID, incidentIDs)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// SetHappened 记下一起事件出了什么事
func (r *aiopsIncidentRepo) SetHappened(ctx context.Context, incidentID, happened string) error {
	query, args := r.dialect.SetHappened(incidentID, happened)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// SetBlamed 记下一起事件多出来的时间或失败花在哪一处
func (r *aiopsIncidentRepo) SetBlamed(ctx context.Context, incidentID, blamed string) error {
	query, args := r.dialect.SetBlamed(incidentID, blamed)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// SetCoGroupRule 记下一起事件按副本归组的规则
func (r *aiopsIncidentRepo) SetCoGroupRule(ctx context.Context, incidentID, rule string) error {
	query, args := r.dialect.SetCoGroupRule(incidentID, rule)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// ListCoGroup 一组里的各起，按开立先后
func (r *aiopsIncidentRepo) ListCoGroup(ctx context.Context, groupID string) ([]*database.AIOpsIncident, error) {
	if groupID == "" {
		return nil, nil
	}
	query, args := r.dialect.SelectCoGroup(groupID)
	return r.queryIncidents(ctx, query, args)
}

// ListForCoGroups 启动时放回归组判断要的事件
func (r *aiopsIncidentRepo) ListForCoGroups(ctx context.Context, since time.Time) ([]*database.AIOpsIncident, error) {
	query, args := r.dialect.SelectForCoGroups(since)
	return r.queryIncidents(ctx, query, args)
}
