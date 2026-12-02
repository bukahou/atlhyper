package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
)

type fakeOwners struct {
	m map[string]*database.IncidentOwner
}

func (f *fakeOwners) Get(context.Context, string) (*database.IncidentOwner, error) { return nil, nil }
func (f *fakeOwners) GetMany(context.Context, []string) (map[string]*database.IncidentOwner, error) {
	return f.m, nil
}
func (f *fakeOwners) Set(context.Context, *database.IncidentOwner) error { return nil }
func (f *fakeOwners) Delete(context.Context, string) error               { return nil }

type fakeDeliveries struct {
	sent map[string]time.Time
}

func (f *fakeDeliveries) List(_ context.Context, opts database.NotifyDeliveryQueryOpts) ([]*database.NotifyDelivery, error) {
	if at, ok := f.sent[opts.Fingerprint]; ok && opts.Status == database.NotifyDeliverySuccess {
		return []*database.NotifyDelivery{{UpdatedAt: at.Add(time.Minute)}, {UpdatedAt: at}}, nil
	}
	return nil, nil
}

func TestWithOwners_Waiting(t *testing.T) {
	sent := time.Now().Add(-10 * time.Minute)
	q := &AIOpsQuery{
		owners:     &fakeOwners{m: map[string]*database.IncidentOwner{"b": {IncidentID: "b", UserID: 1, Name: "王"}}},
		deliveries: &fakeDeliveries{sent: map[string]time.Time{"incident:a": sent, "incident:b": sent, "incident:c": sent}},
	}
	list := []*aiops.Incident{
		{ID: "a", State: aiops.StateIncident}, // 没人认领、通知发出 10 分钟
		{ID: "b", State: aiops.StateIncident}, // 有人认领
		{ID: "c", State: aiops.StateStable},   // 已恢复
		{ID: "d", State: aiops.StateWarning},  // 还没发出过通知
	}
	if err := q.withOwners(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	if w := list[0].WaitingSeconds; w == nil || *w < 599 || *w > 601 {
		t.Errorf("从最早那条算：%v", w)
	}
	if list[1].WaitingSeconds != nil || list[1].Owner == nil || list[2].WaitingSeconds != nil || list[3].WaitingSeconds != nil {
		t.Errorf("有人认领、已恢复、没发过通知的都不给：%+v %+v %+v", list[1], list[2], list[3])
	}
}

// 处理人一栏：有人认领 / 进行中没人认领 / 没人认领就恢复了（自己恢复的）
func TestWithOwners_OwnerStatus(t *testing.T) {
	q := &AIOpsQuery{owners: &fakeOwners{m: map[string]*database.IncidentOwner{"b": {IncidentID: "b", UserID: 1, Name: "王"}, "e": {IncidentID: "e", UserID: 1}}}}
	list := []*aiops.Incident{
		{ID: "a", State: aiops.StateIncident},
		{ID: "b", State: aiops.StateIncident},
		{ID: "c", State: aiops.StateStable},
		{ID: "d", State: aiops.StateWarning},
		{ID: "e", State: aiops.StateStable}, // 关闭后处理人保留
	}
	if err := q.withOwners(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	want := []string{aiops.OwnerUnclaimed, aiops.OwnerClaimed, aiops.OwnerSelfRecovered, aiops.OwnerUnclaimed, aiops.OwnerClaimed}
	for i, inc := range list {
		if inc.OwnerStatus != want[i] {
			t.Errorf("%s：%q，want %q", inc.ID, inc.OwnerStatus, want[i])
		}
	}
}
