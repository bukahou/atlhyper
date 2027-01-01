package services

import (
	"context"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/onboard/conformance"
	"AtlHyper/atlhyper_master/shared/model"
)

// ConformanceQuery 接入体检（满足 service.QueryConformance）：读最新快照里的体检结果，判定交给 conformance 包；
// 代码来源一项另用代码来源（codelocate）的结果
type ConformanceQuery struct {
	store datahub.Store
	code  conformance.CodeSourceLister
}

// NewConformanceQuery 创建 ConformanceQuery
func NewConformanceQuery(store datahub.Store) *ConformanceQuery {
	return &ConformanceQuery{store: store}
}

// SetCodeSources 接上代码来源（主控在建好 codelocate 之后、开始服务之前调一次）；不接时代码来源一项只按资源属性判
func (q *ConformanceQuery) SetCodeSources(c conformance.CodeSourceLister) { q.code = c }

// GetServiceConformance 见 service.QueryConformance
func (q *ConformanceQuery) GetServiceConformance(ctx context.Context, clusterID, namespace, name string, env *string, canSeeNames bool) (*model.ConformanceView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	return conformance.ServiceView(snap.OTel, namespace, name, env, canSeeNames, conformance.LookupFrom(ctx, q.code, clusterID)), nil
}

// ListConformance 见 service.QueryConformance
func (q *ConformanceQuery) ListConformance(ctx context.Context, clusterID string, env *string) (*model.ConformanceListView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	return conformance.ListView(snap.OTel, env, conformance.LookupFrom(ctx, q.code, clusterID)), nil
}
