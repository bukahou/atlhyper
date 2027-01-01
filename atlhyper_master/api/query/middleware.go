package query

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/api/insight"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/middleware/middlewareaccess"
	"AtlHyper/atlhyper_master/middleware/middlewarehealth"
	"AtlHyper/atlhyper_master/middleware/middlewareusers"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// MiddlewareQuery 集群里的数据库与缓存（满足 service.QueryMiddleware）
type MiddlewareQuery struct {
	store  datahub.Store
	engine aiops.Engine // 没有开 AIOps 时为 nil
}

// NewMiddlewareQuery 创建 MiddlewareQuery
func NewMiddlewareQuery(store datahub.Store, engine aiops.Engine) *MiddlewareQuery {
	return &MiddlewareQuery{store: store, engine: engine}
}

// ListMiddleware 见 service.QueryMiddleware
func (q *MiddlewareQuery) ListMiddleware(ctx context.Context, clusterID string) (*model.MiddlewareList, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	if snap == nil {
		return nil, model.ErrSnapshotNotReady
	}
	report := snap.Middleware
	if report == nil {
		out := &model.MiddlewareList{State: model.MiddlewareNotReported, Systems: []model.MiddlewareSystem{}, UnmatchedKeys: []string{}}
		out.Insight = insight.OfMiddleware(out)
		return out, nil
	}
	out := &model.MiddlewareList{State: model.MiddlewareListed, CheckedAt: optionalStamp(&report.CheckedAt), Systems: make([]model.MiddlewareSystem, len(report.Systems)), UnmatchedKeys: []string{}}
	if place := report.Accounts; place != nil {
		out.UnmatchedKeys, out.UnrecognizedKeys = append(out.UnmatchedKeys, place.Unmatched...), place.Unrecognized
	}
	users, known := middlewareusers.Of(snap), middlewareusers.Known(snap)
	switch {
	case !report.Collecting:
		out.State = model.MiddlewareOff
	case len(report.Systems) == 0 && len(users.Places()) == 0:
		out.State = model.MiddlewareNone
	}
	for i := range report.Systems {
		one := middlewarehealth.Judge(&report.Systems[i])
		one.Gauges = middlewarehealth.Gauges(&one)
		one.Main = middlewarehealth.MainGauge(one.Gauges)
		one.Access = middlewareaccess.Of(&report.Systems[i], report)
		out.Systems[i] = one
		if troubleRank(out.Systems[i].Status.Tone) < troubleRank(model.ToneOK) {
			out.Troubled++
		}
	}
	for _, p := range users.Places() {
		out.Systems = append(out.Systems, p.View(report.Systems))
	}
	for i := range out.Systems {
		one := &out.Systems[i]
		one.Users, one.UsersKnown, one.Load = users.View(one.ID), known, users.Load(one.ID)
	}
	slices.SortStableFunc(out.Systems, func(a, b model.MiddlewareSystem) int {
		return cmp.Or(cmp.Compare(middlewareRank(a.Status.Tone), middlewareRank(b.Status.Tone)), strings.Compare(a.ID, b.ID))
	})
	q.addMiddlewareIncidents(ctx, clusterID, out.Systems)
	out.Insight = insight.OfMiddleware(out)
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
