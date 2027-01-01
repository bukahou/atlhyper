// 写材料要读的几样（平台接下来怎么走、归并关系、快照等）的替身
package investigation

import (
	"context"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// fakeDetails 事件详情（与事件页同一份）：按事件号给
type fakeDetails map[string]*aiops.IncidentDetail

func (f fakeDetails) GetIncidentDetail(_ context.Context, id string) (*aiops.IncidentDetail, error) {
	return f[id], nil
}

type fakeTargets map[string]*model.ConditionTargetView

func (f fakeTargets) DescribeTarget(_ context.Context, id string) (*model.ConditionTargetView, error) {
	v, ok := f[id]
	if !ok {
		return nil, model.ErrConditionNotFound
	}
	return v, nil
}

func allowAll(string) bool { return true }

// snapshotStore 只实现 GetSnapshot 的 datahub.Store
type snapshotStore struct {
	datahub.Store
	snap *cluster.ClusterSnapshot
}

func (s *snapshotStore) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return s.snap, nil }

// fakeLinks 固定的归并关系：事件号 → 源头 / 受影响的各起；active 是现在归在哪个源头下
type fakeLinks struct {
	root     map[string]*aiops.IncidentLinkRef
	impacted map[string][]aiops.IncidentLinkRef
	active   map[string]string
	affected map[string][]aiops.IncidentAffected
}

func (f fakeLinks) LinkedRoot(incidentID string) string { return f.active[incidentID] }

func (f fakeLinks) IncidentImpacts(_ context.Context, incidentID string) []aiops.IncidentAffected {
	return f.affected[incidentID]
}

func (f fakeLinks) IncidentLinks(_ context.Context, _, incidentID string) (*aiops.IncidentLinkRef, []aiops.IncidentLinkRef) {
	return f.root[incidentID], f.impacted[incidentID]
}
