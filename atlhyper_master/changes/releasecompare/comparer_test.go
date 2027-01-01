package releasecompare

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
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

type fakeRanges struct {
	ranges map[string][]model.ServiceMetricRange
}

func (f fakeRanges) ServiceUsualRanges(_ context.Context, _, _, name string, _ *string) ([]model.ServiceMetricRange, error) {
	return f.ranges[name], nil
}

func svc99(spans int64, success, p95, p99 float64) apm.APMService {
	s := svc(spans, success, p95)
	s.P99Ms = p99
	return s
}

// changesWithDetails 时间窗里的几次发布，各自的详情由测试给（有没有记下发布那一刻的平时范围）
type changesWithDetails struct{ items []model.ChangeItem }

func (f changesWithDetails) ListChanges(context.Context, model.ChangeListQuery) (*model.ChangeListResponse, error) {
	return &model.ChangeListResponse{Items: f.items}, nil
}

func rollout(id string, at time.Time, detail string) model.ChangeItem {
	return model.ChangeItem{ID: id, At: at.Format(time.RFC3339), Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/web"}, Detail: json.RawMessage(detail), Origin: "argocd"}
}

// 「变坏」拿发布那一刻记下的平时范围判（结论不随之后基线的变化而变）：发布后的错误率或 P99 高过当时的上沿算变坏；
// 没记下当时范围的旧发布只给数（not_recorded）；发布后不满样本门槛只给数；当时基线还在学或没有这个服务的判不了
func TestServiceReleases_VerdictUsesRangeAtRelease(t *testing.T) {
	r1, r2, r3, r4, r5 := now.Add(-10*time.Minute), now.Add(-2*time.Hour), now.Add(-4*time.Hour), now.Add(-6*time.Hour), now.Add(-8*time.Hour)
	atRelease := `{"usualAtRelease":{"web":[{"metric":"errorPct","high":3,"learning":false},{"metric":"p99Ms","high":400,"learning":false}]}}`
	items := []model.ChangeItem{
		rollout("r1", r1, atRelease),       // 发布后才 10 分钟：样本不够
		rollout("r2", r2, atRelease),       // P99 900 > 当时的上沿 400：变坏
		rollout("r3", r3, `{"images":[]}`), // 没记下当时的范围（旧记录）
		rollout("r4", r4, `{"usualAtRelease":{"web":[{"metric":"errorPct","high":3,"learning":true},{"metric":"p99Ms","high":400,"learning":true}]}}`), // 当时还在学
		rollout("r5", r5, `{"usualAtRelease":{}}`), // 记了，但当时这个服务没有基线
	}
	fa := &fakeAPM{stats: map[string]apm.APMService{}}
	for _, at := range []time.Time{r1, r2, r3, r4, r5} {
		fa.stats[stamp(at.Add(-Side))] = svc99(600, 0.99, 120, 300)
	}
	fa.stats[stamp(r1)] = svc99(200, 0.95, 300, 380)
	fa.stats[stamp(r2)] = svc99(500, 0.99, 130, 900)
	fa.stats[stamp(r2.Add(5*time.Minute))] = svc99(420, 0.99, 130, 900) // 换完之后还是这样
	fa.stats[stamp(r3)] = svc99(500, 0.99, 130, 900)
	fa.stats[stamp(r4)] = svc99(500, 0.99, 130, 900)
	fa.stats[stamp(r5)] = svc99(500, 0.99, 130, 900)
	c := NewReleaseComparer(Deps{Snapshots: fakeSnap{}, Changes: changesWithDetails{items}, APM: fa, Now: func() time.Time { return now }})
	got, err := c.ServiceReleases(context.Background(), "c1", "shop", "web", now.Add(-24*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if got.VerdictMinRequests != 30 || got.VerdictMinMinutes != 15 || len(got.Releases) != 5 {
		t.Fatalf("样本门槛随接口下发；五次发布：%+v", got)
	}
	status := func(i int) string { return got.Releases[i].Compare.Verdict.Status }
	if status(0) != model.ReleaseVerdictFewSamples || len(got.Releases[0].Compare.Verdict.Metrics) != 0 {
		t.Errorf("发布后不满 15 分钟：%+v", got.Releases[0].Compare.Verdict)
	}
	v := got.Releases[1].Compare.Verdict
	if v.Status != model.ReleaseVerdictWorse || len(v.Metrics) != 2 || v.Metrics[0].Metric != "errorPct" || v.Metrics[0].Worse || v.Metrics[0].High != 3 ||
		v.Metrics[1].Metric != "p99Ms" || !v.Metrics[1].Worse || v.Metrics[1].After != 900 || v.Metrics[1].High != 400 {
		t.Errorf("P99 高过发布那一刻的上沿：%+v", v)
	}
	if status(2) != model.ReleaseVerdictNotRecorded || len(got.Releases[2].Compare.Verdict.Metrics) != 0 {
		t.Errorf("没记下当时范围的旧发布只给数：%+v", got.Releases[2].Compare.Verdict)
	}
	if a := got.Releases[2].Compare.After; a.P99Ms != 900 {
		t.Errorf("旧发布照样给前后的数 %+v", a)
	}
	if status(3) != model.ReleaseVerdictNoBaseline || status(4) != model.ReleaseVerdictNoBaseline {
		t.Errorf("当时还在学 / 当时没有基线：%s %s", status(3), status(4))
	}
}

// 发布那一刻：按对应规则找出这个工作负载背后的链路服务，各记下错误率与 P99 平时的上沿、学没学完（只记判变坏要用的两项）
func TestUsualAtRelease(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop"}}}}
	snap.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Name: "web-1", Namespace: "shop", OwnerKind: "ReplicaSet", OwnerName: "web-abc"}}}
	snap.ReplicaSets = []cluster.ReplicaSet{{}}
	snap.ReplicaSets[0].Name, snap.ReplicaSets[0].Namespace, snap.ReplicaSets[0].OwnerKind, snap.ReplicaSets[0].OwnerName = "web-abc", "shop", "Deployment", "web"
	snap.OTel = &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "web", Namespace: "shop", SpanCount: 10}, {Name: "other", Namespace: "shop", SpanCount: 3}}}
	ranges := fakeRanges{ranges: map[string][]model.ServiceMetricRange{"web": {
		{Metric: "apm_error_rate", Unit: "pct", High: 1.5},
		{Metric: "apm_p99_latency", Unit: "ms", High: 100.51, Learning: true},
		{Metric: "apm_rps", Unit: "rps", High: 9},
	}}}
	b := NewReleaseBaselines(snapOf{snap}, ranges)
	got := b.UsualAtRelease(context.Background(), "c1", "shop/deployment/web")
	want := map[string][]model.ReleaseUsualRange{"web": {{Metric: "errorPct", High: 1.5}, {Metric: "p99Ms", High: 100.51, Learning: true}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if got := b.UsualAtRelease(context.Background(), "c1", "shop/deployment/nobody"); got == nil || len(got) != 0 {
		t.Errorf("认不出背后的服务：记下空的（表示看过了），不是没记：%+v", got)
	}
	if got := NewReleaseBaselines(snapOf{nil}, ranges).UsualAtRelease(context.Background(), "c1", "shop/deployment/web"); got != nil {
		t.Errorf("读不到快照：不记（之后按没记下处理）：%+v", got)
	}
}

type snapOf struct{ snap *cluster.ClusterSnapshot }

func (s snapOf) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return s.snap, nil
}

// 记下的范围按什么取：fakeRangesBy 记下每次问的（命名空间，服务名，环境）
type fakeRangesBy struct{ asked *[]string }

func (f fakeRangesBy) ServiceUsualRanges(_ context.Context, _, namespace, name string, env *string) ([]model.ServiceMetricRange, error) {
	e := "<nil>"
	if env != nil {
		e = *env
	}
	*f.asked = append(*f.asked, namespace+"/"+name+"@"+e)
	return []model.ServiceMetricRange{{Metric: "apm_error_rate", Unit: "pct", High: 1}}, nil
}

// 服务的命名空间（shop）与工作负载的 K8s 命名空间（shop-dev）不同：按 K8s 落点认出背后的服务，按它的命名空间与环境取范围；
// 记下的仍按服务名分（发布对比按服务名读）
func TestUsualAtRelease_ServiceNamespaceDiffers(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "shop-dev"}}}}
	snap.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Name: "web-1", Namespace: "shop-dev", OwnerKind: "ReplicaSet", OwnerName: "web-abc"}}}
	snap.ReplicaSets = []cluster.ReplicaSet{{}}
	snap.ReplicaSets[0].Name, snap.ReplicaSets[0].Namespace, snap.ReplicaSets[0].OwnerKind, snap.ReplicaSets[0].OwnerName = "web-abc", "shop-dev", "Deployment", "web"
	snap.OTel = &cluster.OTelSnapshot{APMServices: []apm.APMService{{Name: "web", Namespace: "shop", Environment: "dev", K8sNamespace: "shop-dev", WorkloadKind: "Deployment", WorkloadName: "web"}}}
	var asked []string
	got := NewReleaseBaselines(snapOf{snap}, fakeRangesBy{&asked}).UsualAtRelease(context.Background(), "c1", "shop-dev/deployment/web")
	if len(asked) != 1 || asked[0] != "shop/web@dev" {
		t.Errorf("按服务的命名空间与环境取：%v", asked)
	}
	if _, ok := got["web"]; !ok || len(got) != 1 {
		t.Errorf("按服务名记下：%+v", got)
	}
}
