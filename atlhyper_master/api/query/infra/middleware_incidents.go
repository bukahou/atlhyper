package infra

import (
	"context"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
)

var middlewareLog = logger.Module("MiddlewareQuery")

const (
	// middlewareIncidentsLooked 在最近这么多起事件里找中间件自己的（还没好的全在前面）
	middlewareIncidentsLooked = 200
	// middlewareIncidentsEach 一套最多列几起
	middlewareIncidentsEach = 5
)

// addMiddlewareIncidents 每一套最近出过的事，还没好的在前。没有查成时为 nil，页面写没有查成，不当成没有出过事
func (q *MiddlewareQuery) addMiddlewareIncidents(ctx context.Context, clusterID string, systems []model.MiddlewareSystem) {
	found, ok := q.middlewareIncidents(ctx, clusterID)
	if !ok {
		return
	}
	for i := range systems {
		systems[i].Incidents = append([]model.MiddlewareIncident{}, found[systems[i].ID]...)
	}
}

func (q *MiddlewareQuery) middlewareIncidents(ctx context.Context, clusterID string) (map[string][]model.MiddlewareIncident, bool) {
	if q.engine == nil {
		return nil, false
	}
	list, _, err := q.engine.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, ActiveFirst: true, Limit: middlewareIncidentsLooked})
	if err != nil {
		middlewareLog.Warn("读中间件的事件失败", "cluster", clusterID, "err", err)
		return nil, false
	}
	out := map[string][]model.MiddlewareIncident{}
	for _, inc := range list {
		if inc.SubjectType != aiops.EntityMiddleware {
			continue
		}
		id := aiops.MiddlewareID(inc.SubjectNamespace, inc.SubjectName)
		if len(out[id]) == middlewareIncidentsEach {
			continue
		}
		one := model.MiddlewareIncident{ID: inc.ID, StartedAt: stampOf(inc.StartedAt)}
		if inc.ResolvedAt != nil {
			one.ResolvedAt = optionalStamp(inc.ResolvedAt)
		}
		if inc.What != nil && inc.What.Middleware != nil && len(inc.What.Middleware.Findings) > 0 {
			one.Problem = inc.What.Middleware.Findings[0].Code
		}
		out[id] = append(out[id], one)
	}
	return out, true
}
