package releasecompare

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

var now = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

type fakeSnap struct{}

func (fakeSnap) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	snap := &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop"}}}}
	snap.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Name: "web-1", Namespace: "shop", OwnerKind: "ReplicaSet", OwnerName: "web-abc"}}}
	snap.ReplicaSets = []cluster.ReplicaSet{{}}
	snap.ReplicaSets[0].Name, snap.ReplicaSets[0].Namespace, snap.ReplicaSets[0].OwnerKind, snap.ReplicaSets[0].OwnerName = "web-abc", "shop", "Deployment", "web"
	return snap, nil
}

type fakeChanges struct{ got model.ChangeListQuery }

func (f *fakeChanges) ListChanges(_ context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error) {
	f.got = q
	item := func(id string, at time.Time, detail string) model.ChangeItem {
		return model.ChangeItem{ID: id, At: at.Format(time.RFC3339), Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/web"}, Detail: json.RawMessage(detail), Origin: "argocd"}
	}
	return &model.ChangeListResponse{Items: []model.ChangeItem{
		item("r3", now.Add(-10*time.Minute), `{"images":[{"container":"web","from":"a","to":"b"}]}`),
		item("r2b", now.Add(-2*time.Hour+20*time.Second), `{}`),
		item("r2", now.Add(-2*time.Hour), `{"resourcesChanged":true}`),
	}}, nil
}

// fakeAPM 按时间窗给服务统计：窗口开始时刻 → 这段的数；fail 里的开始时刻返回错误
type fakeAPM struct {
	stats map[string]apm.APMService
	fail  map[string]bool
	calls []command.TimeWindow
}

func (f *fakeAPM) RunInto(_ context.Context, _ string, _ string, q command.QueryParams, _ time.Duration, out any) error {
	p := q.(command.QueryTracesParams)
	f.calls = append(f.calls, p.TimeWindow)
	if p.SubAction != command.TraceListServices {
		return errors.New("只该查服务列表")
	}
	if f.fail[p.StartTime] {
		return errors.New("agent down")
	}
	rows := []apm.APMService{{Name: "other", Namespace: "shop", SpanCount: 9}}
	if s, ok := f.stats[p.StartTime]; ok {
		rows = append(rows, s)
	}
	b, _ := json.Marshal(rows)
	*(out.(*json.RawMessage)) = b
	return nil
}

func svc(spans int64, success, p95 float64) apm.APMService {
	return apm.APMService{Name: "web", Namespace: "shop", SpanCount: spans, SuccessRate: success, P95Ms: p95}
}

func stamp(t time.Time) string { return t.Format(time.RFC3339) }

// 时间窗里的发布（同一次同步的两个版本合成一次），新的在前；每次发布前后各 30 分钟的请求量、错误率、P95；
// 发布后还不到 30 分钟的只算到现在；那段时间没有请求的如实为 0；查不到的标 failed
func TestServiceReleases(t *testing.T) {
	r3, r2 := now.Add(-10*time.Minute), now.Add(-2*time.Hour)
	fa := &fakeAPM{
		stats: map[string]apm.APMService{
			stamp(r3.Add(-Side)): svc(600, 0.99, 120),
			stamp(r3):            svc(200, 0.95, 300),
		},
		fail: map[string]bool{stamp(r2): true},
	}
	ch := &fakeChanges{}
	c := NewReleaseComparer(Deps{Snapshots: fakeSnap{}, Changes: ch, APM: fa, Now: func() time.Time { return now }})
	got, err := c.ServiceReleases(context.Background(), "c1", "shop", "web", now.Add(-24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if got.Workload != "shop/deployment/web" || got.SideMinutes != 30 || len(got.Releases) != 2 {
		t.Fatalf("%+v", got)
	}
	if g := ch.got; g.EntityKey != "shop/deployment/web" || len(g.Kinds) != 1 || g.Kinds[0] != "rollout" || !g.From.Equal(now.Add(-24*time.Hour)) {
		t.Errorf("查发布的条件 %+v", g)
	}
	latest := got.Releases[0]
	b, a := latest.Compare.Before, latest.Compare.After
	if latest.At != stamp(r3) || latest.Compare.Status != model.ReleaseCompareOK || b.Requests != 600 || b.ErrorPct != 1 || b.P95Ms != 120 ||
		a.Requests != 200 || a.ErrorPct != 5 || a.P95Ms != 300 || !a.Partial || a.To != stamp(now) || b.Partial || b.From != stamp(r3.Add(-Side)) {
		t.Errorf("最近一次 %+v before %+v after %+v", latest, b, a)
	}
	older := got.Releases[1]
	if older.Change.ID != "r2" || string(older.Change.Detail) != `{"resourcesChanged":true}` || older.Compare.Status != model.ReleaseCompareFailed {
		t.Errorf("合并后的一次、查不到时 %+v %s", older.Compare, older.Change.Detail)
	}
	if older.Compare.Before != nil || older.Compare.After != nil {
		t.Errorf("查不到时不给数 %+v", older.Compare)
	}
}

// 那段时间这个服务没有请求：请求量为 0，其余为 0（不是查不到）；认不出工作负载：没有发布
func TestServiceReleases_NoTrafficAndNoWorkload(t *testing.T) {
	c := NewReleaseComparer(Deps{Snapshots: fakeSnap{}, Changes: &fakeChanges{}, APM: &fakeAPM{}, Now: func() time.Time { return now }})
	got, _ := c.ServiceReleases(context.Background(), "c1", "shop", "web", now.Add(-24*time.Hour), now)
	if b := got.Releases[0].Compare.Before; got.Releases[0].Compare.Status != model.ReleaseCompareOK || b.Requests != 0 || b.ErrorPct != 0 {
		t.Errorf("没有请求 %+v", got.Releases[0].Compare)
	}
	got, _ = c.ServiceReleases(context.Background(), "c1", "shop", "nobody", now.Add(-24*time.Hour), now)
	if got.Workload != "" || len(got.Releases) != 0 {
		t.Errorf("认不出工作负载 %+v", got)
	}
}
