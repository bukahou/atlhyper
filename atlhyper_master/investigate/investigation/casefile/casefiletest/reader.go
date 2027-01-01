// 写材料要读的几样（平台接下来怎么走、归并关系、快照等）的替身
package casefiletest

import (
	"context"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// FakeDetails 事件详情（与事件页同一份）：按事件号给
type FakeDetails map[string]*aiops.IncidentDetail

func (f FakeDetails) GetIncidentDetail(_ context.Context, id string) (*aiops.IncidentDetail, error) {
	return f[id], nil
}

type FakeTargets map[string]*model.ConditionTargetView

func (f FakeTargets) DescribeTarget(_ context.Context, id string) (*model.ConditionTargetView, error) {
	v, ok := f[id]
	if !ok {
		return nil, model.ErrConditionNotFound
	}
	return v, nil
}

func AllowAll(string) bool { return true }

// SnapshotStore 只实现 GetSnapshot 的 datahub.Store
type SnapshotStore struct {
	datahub.Store
	Snap *cluster.ClusterSnapshot
}

func (s *SnapshotStore) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return s.Snap, nil }

// FakeLinks 固定的归并关系：事件号 → 源头 / 受影响的各起；active 是现在归在哪个源头下
type FakeLinks struct {
	root     map[string]*aiops.IncidentLinkRef
	impacted map[string][]aiops.IncidentLinkRef
	Active   map[string]string
	affected map[string][]aiops.IncidentAffected
}

func (f FakeLinks) LinkedRoot(incidentID string) string { return f.Active[incidentID] }

func (f FakeLinks) IncidentImpacts(_ context.Context, incidentID string) []aiops.IncidentAffected {
	return f.affected[incidentID]
}

func (f FakeLinks) IncidentLinks(_ context.Context, _, incidentID string) (*aiops.IncidentLinkRef, []aiops.IncidentLinkRef) {
	return f.root[incidentID], f.impacted[incidentID]
}
