package query

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/middlewarehealth"
	"AtlHyper/atlhyper_master_v2/middlewareusers"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// MiddlewareQuery 集群里的数据库与缓存（满足 service.QueryMiddleware）
type MiddlewareQuery struct{ store datahub.Store }

// NewMiddlewareQuery 创建 MiddlewareQuery
func NewMiddlewareQuery(store datahub.Store) *MiddlewareQuery { return &MiddlewareQuery{store: store} }

// ListMiddleware 见 service.QueryMiddleware
func (q *MiddlewareQuery) ListMiddleware(_ context.Context, clusterID string) (*model.MiddlewareList, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	if snap == nil {
		return nil, model.ErrSnapshotNotReady
	}
	report := snap.Middleware
	if report == nil {
		return &model.MiddlewareList{State: model.MiddlewareNotReported, Systems: []model.MiddlewareSystem{}}, nil
	}
	out := &model.MiddlewareList{State: model.MiddlewareListed, CheckedAt: optionalStamp(&report.CheckedAt), Systems: make([]model.MiddlewareSystem, len(report.Systems))}
	users, known := middlewareusers.Of(snap), middlewareusers.Known(snap)
	switch {
	case !report.Collecting:
		out.State = model.MiddlewareOff
	case len(report.Systems) == 0 && len(users.Places()) == 0:
		out.State = model.MiddlewareNone
	}
	for i := range report.Systems {
		out.Systems[i] = middlewarehealth.Judge(&report.Systems[i])
		if troubleRank(out.Systems[i].Status.Tone) < troubleRank(model.ToneOK) {
			out.Troubled++
		}
	}
	for _, p := range users.Places() {
		out.Systems = append(out.Systems, p.View(report.Systems))
	}
	for i := range out.Systems {
		one := &out.Systems[i]
		one.Users, one.UsersKnown = users.View(one.ID), known
	}
	slices.SortStableFunc(out.Systems, func(a, b model.MiddlewareSystem) int {
		return cmp.Or(cmp.Compare(middlewareRank(a.Status.Tone), middlewareRank(b.Status.Tone)), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

// databasesBehind 拓扑里的数据库节点是哪几套。caller 是调用方的节点编号，空串是全部服务；认不出、Station 没有报时为空
func databasesBehind(snap *cluster.ClusterSnapshot) func(caller, databaseNode string) []model.MiddlewareRef {
	if !middlewareusers.Known(snap) {
		return func(string, string) []model.MiddlewareRef { return nil }
	}
	users := middlewareusers.Of(snap)
	return func(caller, node string) []model.MiddlewareRef {
		return users.Refs(caller, node, snap.Middleware.Systems)
	}
}

// middlewareRank 有事的在前，没有数的在最后
func middlewareRank(tone model.Tone) int {
	if tone == model.ToneUnknown {
		return troubleRank(model.ToneOK) + 1
	}
	return troubleRank(tone)
}
