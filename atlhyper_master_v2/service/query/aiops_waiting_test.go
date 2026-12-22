package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
)

type fakeOwners struct {
	m        map[string]*database.IncidentOwner
	versions map[string]int64
}

func (f *fakeOwners) Get(context.Context, string) (*database.IncidentOwner, error) { return nil, nil }
func (f *fakeOwners) Ownerships(_ context.Context, ids []string) (map[string]database.IncidentOwnership, error) {
	out := map[string]database.IncidentOwnership{}
	for _, id := range ids {
		out[id] = database.IncidentOwnership{Owner: f.m[id], Version: f.versions[id]}
	}
	return out, nil
}
func (f *fakeOwners) Set(context.Context, *database.IncidentOwner) error { return nil }
func (f *fakeOwners) Delete(context.Context, string) error               { return nil }
func (f *fakeOwners) Change(context.Context, database.OwnerChange) error { return nil }

type fakeDeliveries struct {
	sent map[string]time.Time
	// resolvedOnly 只有恢复消息发成功的（触发都没发出去）
	resolvedOnly map[string]time.Time
}

func (f *fakeDeliveries) List(_ context.Context, opts database.NotifyDeliveryQueryOpts) ([]*database.NotifyDelivery, error) {
	if at, ok := f.resolvedOnly[opts.Fingerprint]; ok && opts.Status == database.NotifyDeliverySuccess {
		return []*database.NotifyDelivery{{Kind: "resolved", UpdatedAt: at}}, nil
	}
	if at, ok := f.sent[opts.Fingerprint]; ok && opts.Status == database.NotifyDeliverySuccess {
		return []*database.NotifyDelivery{{Kind: "repeat", UpdatedAt: at.Add(time.Minute)}, {Kind: "firing", UpdatedAt: at}}, nil
	}
	return nil, nil
}

func TestWithOwners_Waiting(t *testing.T) {
	sent := time.Now().Add(-10 * time.Minute)
	q := &AIOpsQuery{
		owners:     &fakeOwners{m: map[string]*database.IncidentOwner{"b": {IncidentID: "b", UserID: 1, Name: "王"}}, versions: map[string]int64{"b": 3, "c": 2}},
		deliveries: &fakeDeliveries{sent: map[string]time.Time{"incident:a": sent, "incident:b": sent, "incident:c": sent}, resolvedOnly: map[string]time.Time{"incident:e": sent}},
	}
	list := []*aiops.Incident{
		{ID: "a", State: aiops.StateIncident}, // 没人认领、通知发出 10 分钟
		{ID: "b", State: aiops.StateIncident}, // 有人认领
		{ID: "c", State: aiops.StateStable},   // 已恢复
		{ID: "d", State: aiops.StateWarning},  // 还没发出过通知
		{ID: "e", State: aiops.StateWarning},  // 复发后进行中：只有上一轮的恢复消息发成功（恢复消息不算要人响应的通知）
	}
	if err := q.withOwners(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	if w := list[0].WaitingSeconds; w == nil || *w < 599 || *w > 601 {
		t.Errorf("从最早那条算：%v", w)
	}
	// 处理人版本照库里的给（放手后没人的也有版本），没改过处理人的为 0
	if list[0].OwnerVersion != 0 || list[1].OwnerVersion != 3 || list[2].OwnerVersion != 2 || list[3].OwnerVersion != 0 {
		t.Errorf("处理人版本：%d %d %d %d", list[0].OwnerVersion, list[1].OwnerVersion, list[2].OwnerVersion, list[3].OwnerVersion)
	}
	if list[1].WaitingSeconds != nil || list[1].Owner == nil || list[2].WaitingSeconds != nil || list[3].WaitingSeconds != nil || list[4].WaitingSeconds != nil {
		t.Errorf("有人认领、已恢复、没发过通知（含只发过恢复消息）的都不给：%+v %+v %+v %+v", list[1], list[2], list[3], list[4])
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

type fakeIncidentPlans struct {
	rows []*database.ActionPlan
	got  database.ActionPlanQuery
}

func (f *fakeIncidentPlans) List(_ context.Context, q database.ActionPlanQuery) ([]*database.ActionPlan, error) {
	f.got = q
	var out []*database.ActionPlan
	for _, r := range f.rows {
		for _, id := range q.IncidentIDs {
			if r.IncidentID == id && (q.ClusterID == "" || r.ClusterID == q.ClusterID) && (len(q.Statuses) == 0 || r.Status == q.Statuses[0]) {
				out = append(out, r)
			}
		}
	}
	return out, nil
}

// 没人认领就恢复了、有达标的方案：按方案恢复（几份、谁批准的，按批准先后去重）；方案没达标的仍是自己恢复的；有人认领的照旧
func TestWithOwners_PlanRecovered(t *testing.T) {
	at := time.Date(2026, 12, 4, 14, 32, 0, 0, time.UTC)
	const scaleChange = `{"kind":"scale","replicas":3}`
	plans := &fakeIncidentPlans{rows: []*database.ActionPlan{
		{ID: "p2", IncidentID: "c", ChangeJSON: scaleChange, Status: "succeeded", ApprovedBy: "bob", ApprovedAt: at.Add(time.Minute)},
		{ID: "p1", IncidentID: "c", ChangeJSON: scaleChange, Status: "succeeded", ApprovedBy: "alice", ApprovedAt: at},
		{ID: "p3", IncidentID: "c", ChangeJSON: scaleChange, Status: "succeeded", ApprovedBy: "alice", ApprovedAt: at.Add(2 * time.Minute)},
		{ID: "p6", IncidentID: "c", ChangeJSON: scaleChange, Status: "succeeded", ApprovedBy: "atlhyper", ApprovedAt: at.Add(3 * time.Minute)},
		{ID: "p4", IncidentID: "f", ChangeJSON: scaleChange, Status: "rolled_back", ApprovedBy: "alice", ApprovedAt: at},
		{ID: "p5", IncidentID: "e", ChangeJSON: scaleChange, Status: "succeeded", ApprovedBy: "alice", ApprovedAt: at},
	}}
	q := &AIOpsQuery{owners: &fakeOwners{m: map[string]*database.IncidentOwner{"e": {IncidentID: "e", UserID: 1}}}, plans: plans}
	list := []*aiops.Incident{
		{ID: "a", State: aiops.StateIncident},
		{ID: "c", State: aiops.StateRecovery},
		{ID: "e", State: aiops.StateStable},
		{ID: "f", State: aiops.StateStable},
	}
	if err := q.withOwners(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	want := []string{aiops.OwnerUnclaimed, aiops.OwnerPlanRecovered, aiops.OwnerClaimed, aiops.OwnerSelfRecovered}
	for i, inc := range list {
		if inc.OwnerStatus != want[i] {
			t.Errorf("%s：%q，want %q", inc.ID, inc.OwnerStatus, want[i])
		}
	}
	if r := list[1].PlanRecovery; r == nil || r.Plans != 4 || len(r.ApprovedBy) != 2 || r.ApprovedBy[0] != "alice" || r.ApprovedBy[1] != "bob" || !r.Auto {
		t.Errorf("按方案恢复：%+v", r)
	}
	if list[0].PlanRecovery != nil || list[3].PlanRecovery != nil {
		t.Error("其余不给")
	}
	if len(plans.got.IncidentIDs) != 2 || plans.got.Statuses[0] != "succeeded" {
		t.Errorf("只查没人认领、已恢复的那几起的达标方案：%+v", plans.got)
	}
}

// 只有改了对象的方案才算「按方案恢复」：抓剖析只读，做成了也没改任何东西；认不出种类的、读不出内容的不算，批准人也不列
func TestWithOwners_PlanRecoveredNeedsChange(t *testing.T) {
	at := time.Date(2026, 12, 4, 14, 32, 0, 0, time.UTC)
	row := func(id, incident, change, by string) *database.ActionPlan {
		return &database.ActionPlan{ID: id, IncidentID: incident, ChangeJSON: change, Status: "succeeded", ApprovedBy: by, ApprovedAt: at}
	}
	plans := &fakeIncidentPlans{rows: []*database.ActionPlan{
		row("p1", "profile", `{"kind":"capture_profile"}`, "alice"),
		row("p2", "mixed", `{"kind":"capture_profile"}`, "alice"),
		row("p3", "mixed", `{"kind":"restart"}`, "bob"),
		row("p4", "unknown", `{"kind":"something_else"}`, "alice"),
		row("p5", "broken", `{`, "alice"),
	}}
	q := &AIOpsQuery{owners: &fakeOwners{}, plans: plans}
	list := []*aiops.Incident{
		{ID: "profile", State: aiops.StateStable}, {ID: "mixed", State: aiops.StateStable},
		{ID: "unknown", State: aiops.StateStable}, {ID: "broken", State: aiops.StateStable},
	}
	if err := q.withOwners(context.Background(), list); err != nil {
		t.Fatal(err)
	}
	for i, inc := range list {
		if i == 1 {
			continue
		}
		if inc.OwnerStatus != aiops.OwnerSelfRecovered || inc.PlanRecovery != nil {
			t.Errorf("%s：没有改动对象的方案，应是自己恢复的：%q %+v", inc.ID, inc.OwnerStatus, inc.PlanRecovery)
		}
	}
	if r := list[1].PlanRecovery; list[1].OwnerStatus != aiops.OwnerPlanRecovered || r == nil || r.Plans != 1 || len(r.ApprovedBy) != 1 || r.ApprovedBy[0] != "bob" {
		t.Errorf("mixed：只算重启那一份、只列它的批准人：%q %+v", list[1].OwnerStatus, r)
	}
}
