package query

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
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
	switch {
	case !report.Collecting:
		out.State = model.MiddlewareOff
	case len(report.Systems) == 0:
		out.State = model.MiddlewareNone
	}
	for i := range report.Systems {
		out.Systems[i] = convert.MiddlewareSystem(&report.Systems[i])
		if troubleRank(out.Systems[i].Status.Tone) < troubleRank(model.ToneOK) {
			out.Troubled++
		}
	}
	slices.SortStableFunc(out.Systems, func(a, b model.MiddlewareSystem) int {
		return cmp.Or(cmp.Compare(middlewareRank(a.Status.Tone), middlewareRank(b.Status.Tone)), strings.Compare(a.ID, b.ID))
	})
	return out, nil
}

// middlewareRank 有事的在前，没有数的在最后
func middlewareRank(tone model.Tone) int {
	if tone == model.ToneUnknown {
		return troubleRank(model.ToneOK) + 1
	}
	return troubleRank(tone)
}
