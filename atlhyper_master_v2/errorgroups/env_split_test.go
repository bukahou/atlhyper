package errorgroups

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// 同名服务在两个命名空间 / 两个环境里的同一种错误；分法改之前它们是一种（旧指纹相同）
var (
	keyLibDev  = apm.ErrorGroupKey{Service: "library", Namespace: "shop-dev", Environment: "dev", ErrorType: "Timeout", Operation: "GET /books"}
	keyLibProd = apm.ErrorGroupKey{Service: "library", Namespace: "shop", Environment: "prod", ErrorType: "Timeout", Operation: "GET /books"}
	// 没报环境的服务（旧版 Agent 的也一样）：指纹带命名空间，同样从旧指纹接上
	keyCartNoEnv = apm.ErrorGroupKey{Service: "cart", Namespace: "shop", ErrorType: "", Operation: "POST /cart"}
)

type fakeWatchers map[string]string

func (f fakeWatchers) WatchingIncidents(context.Context, string) (map[string]string, error) { return f, nil }

// seedLegacyRow 分法改之前记下的一行（第 3 版，旧指纹），可选标为已知
func seedLegacyRow(t *testing.T, r database.ErrorGroupRepository, k apm.ErrorGroupKey, first time.Time, knownBy string) string {
	t.Helper()
	ctx := context.Background()
	fp := LegacyFingerprint(k)
	if err := r.UpsertGroup(ctx, &database.ErrorGroup{ClusterID: "c1", Fingerprint: fp, Service: k.Service, Namespace: k.Namespace,
		ErrorType: k.ErrorType, Operation: k.Operation, FirstSeen: first, LastSeen: first.Add(time.Hour), Scheme: apm.ErrorGroupLegacyScheme}); err != nil {
		t.Fatal(err)
	}
	if knownBy != "" {
		if _, err := r.SetKnown(ctx, "c1", fp, knownBy, first.Add(2*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	return fp
}

func envSplitAgent(t0 time.Time) *fakeAgent {
	return &fakeAgent{groups: func(p command.QueryTracesParams) apm.ErrorGroupsResult {
		groups := []apm.ErrorGroupStat{stat(keyLibDev, 3, t0.Add(-5*time.Minute)), stat(keyLibProd, 5, t0.Add(-5*time.Minute)), stat(keyCartNoEnv, 2, t0.Add(-5*time.Minute))}
		for i := range groups {
			groups[i].Buckets = []int64{1, 2}
		}
		if p.Group {
			kept := groups[:0]
			for _, g := range groups {
				if g.Service == p.Service && g.Operation == p.Operation && (p.Namespace == "" || g.Namespace == p.Namespace) && (p.Env == nil || g.Environment == *p.Env) {
					kept = append(kept, g)
				}
			}
			groups = kept
		}
		return apm.ErrorGroupsResult{From: t0.Add(-time.Hour), To: t0, StepSeconds: 1800, Groups: groups, ServiceRequests: map[string]int64{"library": 100, "cart": 10},
			ServiceEnvRequests: []apm.ServiceRequestCount{{Namespace: "shop-dev", Service: "library", Environment: "dev", Count: 30}, {Namespace: "shop", Service: "library", Environment: "prod", Count: 70}, {Namespace: "shop", Service: "cart", Count: 10}}}
	}}
}

// 指纹带命名空间与环境：同名服务两个环境的同一种错误分成两种；新的一种第一次出现时按旧指纹继承「第一次出现、已知」
// （没报环境的服务指纹也变了，同样接上）；环境筛选的选项由后端给，按环境筛
func TestEnvSplit_TwoKindsInheritKnown(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := envSplitAgent(t0)
	s, r := newTestService(t, agent, t0)
	ctx := context.Background()
	legacyLib := seedLegacyRow(t, r, keyLibDev, t0.Add(-72*time.Hour), "alice")
	legacyCart := seedLegacyRow(t, r, keyCartNoEnv, t0.Add(-48*time.Hour), "bob")
	if LegacyFingerprint(keyLibProd) != legacyLib {
		t.Fatal("两个环境的旧指纹相同")
	}
	if Fingerprint(keyLibDev) == Fingerprint(keyLibProd) || Fingerprint(keyCartNoEnv) == legacyCart {
		t.Fatal("指纹带命名空间与环境：两个环境是两种；没报环境的也与旧指纹不同")
	}
	s.refreshAll()

	for _, k := range []apm.ErrorGroupKey{keyLibDev, keyLibProd, keyCartNoEnv} {
		g, found, err := r.GetGroup(ctx, "c1", Fingerprint(k))
		if err != nil || !found {
			t.Fatalf("%+v 没记下：%v", k, err)
		}
		wantFirst, wantBy := t0.Add(-72*time.Hour), "alice"
		if k == keyCartNoEnv {
			wantFirst, wantBy = t0.Add(-48*time.Hour), "bob"
		}
		if !g.FirstSeen.Equal(wantFirst) || g.KnownBy != wantBy || g.LegacyFingerprint != LegacyFingerprint(k) || g.Environment != k.Environment {
			t.Errorf("%s/%s@%s 继承第一次出现与已知：%+v", k.Namespace, k.Service, k.Environment, g)
		}
	}

	list, err := s.List(ctx, ListQuery{ClusterID: "c1", From: t0.Add(-time.Hour), To: t0})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 3 {
		t.Fatalf("三种：%+v", list.Items)
	}
	for _, it := range list.Items {
		if it.State != model.ErrorStateKnown {
			t.Errorf("%s@%s 上线后不变成新出现：%s", it.Service, it.Environment, it.State)
		}
		if it.Service == "library" && it.Environment == "prod" && it.Affected.Pct != pct(5, 70) {
			t.Errorf("影响的请求占比按这个环境的入口请求数：%v", it.Affected.Pct)
		}
	}
	if len(list.Environments) != 3 {
		t.Errorf("环境的选项（含未标环境）：%+v", list.Environments)
	}
	prod := "prod"
	only, _ := s.List(ctx, ListQuery{ClusterID: "c1", From: t0.Add(-time.Hour), To: t0, Env: &prod})
	if len(only.Items) != 1 || only.Items[0].Environment != "prod" || len(only.Environments) != 3 || only.Summary.Kinds != 1 {
		t.Errorf("按环境筛：%+v / %+v", only.Items, only.Environments)
	}
	group, _ := s.List(ctx, ListQuery{ClusterID: "c1", From: t0.Add(-time.Hour), To: t0, EnvGroup: apm.EnvGroupProduction})
	if len(group.Items) != 2 || group.Summary.Kinds != 2 {
		t.Errorf("正式：写了 prod 的与没写环境的各一种：%+v", group.Items)
	}
}

// 盯着旧指纹的告警条件：几个环境合起来算（读数与分法改之前一样）；条件开的事件在新的几种上照样标出
func TestEnvSplit_LegacyConditionCountsAllKinds(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := envSplitAgent(t0)
	s, r := newTestService(t, agent, t0)
	ctx := context.Background()
	legacy := seedLegacyRow(t, r, keyLibDev, t0.Add(-72*time.Hour), "")
	s.SetWatchers(fakeWatchers{legacy: "inc-9"})
	for i := 0; i <= 5; i++ {
		s.now = func() time.Time { return t0.Add(time.Duration(i) * time.Minute) }
		s.refreshAll()
	}
	got, ok, err := s.RecentErrorCount(ctx, "c1", legacy, 5*time.Minute)
	if err != nil || !ok || got.Count != 5*(3+5) || got.Regrouped {
		t.Errorf("旧指纹的次数 = 两个环境之和：%+v ok=%v err=%v", got, ok, err)
	}
	if got, ok, _ := s.RecentErrorCount(ctx, "c1", Fingerprint(keyLibProd), 5*time.Minute); !ok || got.Count != 5*5 {
		t.Errorf("新指纹只数这一个环境：%+v %v", got, ok)
	}

	agent.calls = nil
	series, err := s.ErrorCountSeries(ctx, "c1", legacy, t0.Add(-time.Hour), t0, 30*time.Minute)
	if err != nil || len(series.Buckets) != 2 || series.Buckets[0] != 2 || series.Buckets[1] != 4 {
		t.Fatalf("回放按旧指纹：几个环境逐格相加：%+v err=%v", series, err)
	}
	if p := agent.lastGroup(); !p.Group || p.Namespace != "" || p.Env != nil || p.Limit != maxSuccessors {
		t.Errorf("旧指纹不按命名空间与环境筛：%+v", p)
	}
	if _, err := s.ErrorCountSeries(ctx, "c1", Fingerprint(keyLibProd), t0.Add(-time.Hour), t0, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	if p := agent.lastGroup(); p.Namespace != "shop" || p.Env == nil || *p.Env != "prod" || p.Limit != 1 {
		t.Errorf("新指纹按命名空间与环境精确到一种：%+v", p)
	}

	list, _ := s.List(ctx, ListQuery{ClusterID: "c1", From: t0.Add(-time.Hour), To: t0})
	for _, it := range list.Items {
		if it.Service == "library" && it.IncidentID != "inc-9" {
			t.Errorf("盯着旧指纹的条件开的事件标在新的几种上：%s@%s %q", it.Service, it.Environment, it.IncidentID)
		}
	}
}

// 旧链接（旧指纹）打开不报错：数是几种合起来的，列出现在分成的几种；旧那一行过了保留期也认得出；认不出的照样说没有
func TestEnvSplit_LegacyDetail(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := envSplitAgent(t0)
	s, r := newTestService(t, agent, t0)
	ctx := context.Background()
	legacy := seedLegacyRow(t, r, keyLibDev, t0.Add(-72*time.Hour), "alice")
	for i := 0; i <= 5; i++ {
		s.now = func() time.Time { return t0.Add(time.Duration(i) * time.Minute) }
		s.refreshAll()
	}

	d, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: legacy, From: t0.Add(-time.Hour), To: t0, CanReadContent: true})
	if err != nil {
		t.Fatal(err)
	}
	if d.Group.Fingerprint != legacy || d.Group.Count != 8 || d.Group.Environment != "" || len(d.SplitInto) != 2 || d.Regrouped || !d.Group.Known {
		t.Errorf("旧指纹的详情：%+v splitInto=%+v", d.Group, d.SplitInto)
	}
	if d.CodeWindow.Env != nil {
		t.Errorf("旧指纹（几个环境合起来）找仓库不分环境：%v", *d.CodeWindow.Env)
	}
	d, err = s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: Fingerprint(keyLibProd), From: t0.Add(-time.Hour), To: t0, CanReadContent: true})
	if err != nil || d.Group.Count != 5 || d.Group.Environment != "prod" || len(d.SplitInto) != 0 {
		t.Errorf("新指纹的详情只看这一种：%+v %v", d, err)
	}
	if d.CodeWindow.Env == nil || *d.CodeWindow.Env != "prod" {
		t.Errorf("报了环境的按这个环境找仓库：%+v", d.CodeWindow)
	}

	// 旧那一行过了保留期：按现在分成的几种认
	if _, err := r.DeleteBefore(ctx, t0.Add(-24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := r.GetGroup(ctx, "c1", legacy); found {
		t.Fatal("旧那一行应已清掉")
	}
	if b, found, err := s.GroupBrief(ctx, "c1", legacy); err != nil || !found || b.Environment != "" || b.Fingerprint != legacy {
		t.Errorf("条件盯的旧指纹照样写得出是哪一种：%+v %v %v", b, found, err)
	}
	if _, ok, _ := s.RecentErrorCount(ctx, "c1", legacy, 5*time.Minute); !ok {
		t.Error("旧指纹照样数得出")
	}
	if d, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: legacy, From: t0.Add(-time.Hour), To: t0}); err != nil || d.Group.Count != 8 || len(d.SplitInto) != 2 {
		t.Errorf("旧链接照样打得开：%+v %v", d, err)
	}
	if _, err := s.Detail(ctx, DetailQuery{ClusterID: "c1", Fingerprint: "0000000000000000", From: t0.Add(-time.Hour), To: t0}); !errors.Is(err, model.ErrErrorGroupNotFound) {
		t.Errorf("认不出的指纹说没有：%v", err)
	}
	// ⌘K 搜索不再列已分成几种的旧那一行（这里已清掉）；列现在的几种
	cands, _ := s.SearchCandidates(ctx, "c1")
	if len(cands) != 3 {
		t.Errorf("搜索候选：%+v", cands)
	}
}

// 一种错误挂到哪起进行中的事件：同名服务另一个环境的事件不算
func TestEnvSplit_IncidentByEnvironment(t *testing.T) {
	active := []*aiops.Incident{
		{ID: "inc-dev", Subject: aiops.ServiceKey("shop", "library", "dev"), SubjectNamespace: "shop", SubjectName: "library"},
		{ID: "inc-prod", Subject: aiops.ServiceKey("shop", "library", "prod"), SubjectNamespace: "shop", SubjectName: "library"},
	}
	if got := incidentFor(nil, active, "shop", "library", "prod"); got != "inc-prod" {
		t.Errorf("按环境挂：%q", got)
	}
	if got := incidentFor(nil, active, "shop", "library", ""); got != "inc-dev" {
		t.Errorf("没报环境（旧版 Agent）时与以前一样按名字挂第一起：%q", got)
	}
	owners := map[string]string{aiops.ServiceKey("shop", "library", "dev"): "inc-a", aiops.ServiceKey("shop", "library", "prod"): "inc-b"}
	if got := ownerOfService(owners, "shop", "library", "prod"); got != "inc-b" {
		t.Errorf("被连带对象按带环境的键：%q", got)
	}
	if got := ownerOfService(owners, "shop", "library", "test"); got != "" {
		t.Errorf("别的环境不挂：%q", got)
	}
}

// 上线后还没再出现过（没按新指纹记进库）的一种：列表读它旧指纹那一行（第一次出现、已知、各回），不变成「新出现」；
// 在页面上标为已知时先按新指纹记进库（按旧指纹继承）再标
func TestEnvSplit_NotYetRecordedReadsLegacyRow(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	agent := envSplitAgent(t0)
	s, r := newTestService(t, agent, t0)
	ctx := context.Background()
	seedLegacyRow(t, r, keyLibDev, t0.Add(-72*time.Hour), "alice")
	seedLegacyRow(t, r, keyCartNoEnv, t0.Add(-48*time.Hour), "")
	// 没刷新（上线后这几种还没再出现）：库里只有旧那两行
	list, err := s.List(ctx, ListQuery{ClusterID: "c1", From: t0.Add(-time.Hour), To: t0})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range list.Items {
		if it.State == model.ErrorStateNew {
			t.Errorf("%s@%s 上线后没再出现也不变成新出现：%+v", it.Service, it.Environment, it)
		}
		if it.Service == "library" && (!it.Known || it.FirstSeen != stamp(t0.Add(-72*time.Hour))) {
			t.Errorf("读旧指纹那一行的已知与第一次出现：%+v", it)
		}
	}
	fp := Fingerprint(keyCartNoEnv)
	if err := s.MarkKnown(ctx, "c1", fp, "bob"); err != nil {
		t.Fatalf("还没记进库的一种也标得上：%v", err)
	}
	if g, found, _ := r.GetGroup(ctx, "c1", fp); !found || g.KnownBy != "bob" || !g.FirstSeen.Equal(t0.Add(-48*time.Hour)) {
		t.Errorf("先记进库（继承第一次出现）再标：%+v %v", g, found)
	}
	if err := s.MarkKnown(ctx, "c1", "0000000000000000", "bob"); !errors.Is(err, model.ErrErrorGroupNotFound) {
		t.Errorf("认不出的指纹：%v", err)
	}
}
