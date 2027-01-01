package sloview

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// windowSource 有路由映射的集群（dev 的样子）：每个域名一个后端，快照里各窗口的入口数据分别给
type windowSource struct {
	*fakeSource
	routes map[string]string // 域名 → 后端 serviceKey
}

func (w windowSource) GetSLOAllDomains(context.Context, string) ([]string, error) {
	out := make([]string, 0, len(w.routes))
	for d := range w.routes {
		out = append(out, d)
	}
	sort.Strings(out)
	return out, nil
}

func (w windowSource) GetSLORouteMappingsByDomain(_ context.Context, _ string, domain string) ([]*model.SLORouteMapping, error) {
	key, ok := w.routes[domain]
	if !ok {
		return nil, nil
	}
	return []*model.SLORouteMapping{{Domain: domain, PathPrefix: "/", ServiceKey: key, ServiceName: "web", Namespace: key[:len(key)-len("/web")]}}, nil
}

// ingressOf 一个后端在一个窗口里的数：请求、5xx、P95
func ingressOf(key string, total, bad int64, p95 float64) slomodel.IngressSLO {
	it := slomodel.IngressSLO{ServiceKey: key, TotalRequests: total, TotalErrors: bad, P95Ms: p95}
	if total > 0 {
		it.ErrorRate = float64(bad) / float64(total) * 100
		it.SuccessRate = 100 - it.ErrorRate
	}
	return it
}

// devLikeSource 照 12-05 dev 的读数造的四个入口（目标都是 99% / 300ms / 7 天）：
//   - busy：有真实流量，7 天里预算还剩六成多，各窗口的错误率不同
//   - burnt：7 天里 574 个坏请求、预算早已用完；最近 24 小时一个错都没有
//   - burning：7 天里还剩一半预算，最近 3 天错误率 2%（燃烧率 2）
//   - quiet：哪个窗口都没有请求
func devLikeSource(windows ...string) windowSource {
	all := map[string][]slomodel.IngressSLO{
		"1h":  {ingressOf("busy/web", 2987, 0, 90), ingressOf("burnt/web", 32, 0, 80), ingressOf("burning/web", 100, 2, 100)},
		"6h":  {ingressOf("busy/web", 7055, 0, 95), ingressOf("burnt/web", 240, 0, 80), ingressOf("burning/web", 600, 12, 100)},
		"24h": {ingressOf("busy/web", 18053, 113, 156), ingressOf("burnt/web", 1322, 0, 94), ingressOf("burning/web", 1000, 20, 120)},
		"3d":  {ingressOf("busy/web", 32775, 145, 150), ingressOf("burnt/web", 8124, 574, 200), ingressOf("burning/web", 2000, 40, 120)},
		"7d":  {ingressOf("busy/web", 49194, 178, 140), ingressOf("burnt/web", 9321, 574, 210), ingressOf("burning/web", 10000, 50, 110)},
	}
	if len(windows) == 0 {
		windows = slomodel.Windows
	}
	snap := &cluster.OTelSnapshot{SLOWindows: map[string]*slomodel.SLOWindowData{}}
	for _, w := range windows {
		snap.SLOWindows[w] = &slomodel.SLOWindowData{Current: all[w]}
	}
	return windowSource{
		fakeSource: &fakeSource{otel: snap},
		routes: map[string]string{
			"busy.example.com": "busy/web", "burnt.example.com": "burnt/web",
			"burning.example.com": "burning/web", "quiet.example.com": "quiet/web",
		},
	}
}

// 接口上看到的样子（按 JSON 读，空就是 null）
type domainWire struct {
	Domain               string   `json:"domain"`
	Status               string   `json:"status"`
	ErrorBudgetRemaining *float64 `json:"errorBudgetRemaining"`
	Budget               *struct {
		RemainingPct float64  `json:"remainingPct"`
		ExhaustHours *float64 `json:"exhaustHours"`
	} `json:"budget"`
}

type domainsWire struct {
	Domains []domainWire `json:"domains"`
	Summary struct {
		Passing        int      `json:"passing"`
		NoData         int      `json:"noData"`
		AvgErrorBudget *float64 `json:"avgErrorBudget"`
		TightestBudget *struct {
			Host  string  `json:"host"`
			Value float64 `json:"value"`
		} `json:"tightestBudget"`
	} `json:"summary"`
}

func domainsOnWire(t *testing.T, src Source, window string) domainsWire {
	t.Helper()
	resp, err := Domains(context.Background(), src, "c1", window, Environments{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	var out domainsWire
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func wireDomain(t *testing.T, resp domainsWire, host string) domainWire {
	t.Helper()
	for _, d := range resp.Domains {
		if d.Domain == host {
			return d
		}
	}
	t.Fatalf("没有 %s", host)
	return domainWire{}
}

func budgetText(b *struct {
	RemainingPct float64  `json:"remainingPct"`
	ExhaustHours *float64 `json:"exhaustHours"`
}) string {
	if b == nil {
		return "没有预算"
	}
	return "剩 " + numText(&b.RemainingPct) + "%，多久用完 " + numText(b.ExhaustHours)
}

func numText(p *float64) string {
	if p == nil {
		return "null"
	}
	b, _ := json.Marshal(*p)
	return string(b)
}

// 错误预算、达标与否只按目标自己的窗口（7 天）算：顶栏换哪个查看窗口，这几项都不变
func TestDomains_BudgetAndStatusFollowTargetWindow(t *testing.T) {
	src := devLikeSource()
	// 7 天：允许 floor(49194 × 1%) = 491 个，用了 178 个
	wantBusy := (491.0 - 178.0) / 491.0 * 100
	for _, w := range slomodel.Windows {
		resp := domainsOnWire(t, src, w)
		busy := wireDomain(t, resp, "busy.example.com")
		if busy.ErrorBudgetRemaining == nil || math.Abs(*busy.ErrorBudgetRemaining-wantBusy) > 0.01 || busy.Status != statusHealthy {
			t.Errorf("%s 查看窗口：busy 预算 %s、状态 %s，want %.2f / healthy", w, numText(busy.ErrorBudgetRemaining), busy.Status, wantBusy)
		}
		burnt := wireDomain(t, resp, "burnt.example.com")
		if burnt.ErrorBudgetRemaining == nil || *burnt.ErrorBudgetRemaining > 0 || burnt.Status != statusCritical {
			t.Errorf("%s 查看窗口：burnt 预算 %s、状态 %s，want 已用完 / critical", w, numText(burnt.ErrorBudgetRemaining), burnt.Status)
		}
		if resp.Summary.Passing != 2 {
			t.Errorf("%s 查看窗口：达标 %d 个，want 2（busy、burning）", w, resp.Summary.Passing)
		}
	}
}

// 多久用完：只有在烧（燃烧率 > 1）且还有剩余时才给；已用完、没在烧时是空（不是 0）。剩余与燃烧率都按目标窗口
func TestDomains_ExhaustOnlyWhenBurningWithBudgetLeft(t *testing.T) {
	for _, w := range slomodel.Windows {
		resp := domainsOnWire(t, devLikeSource(), w)
		// 0 个坏请求的查看窗口里也不说「多久用完」：7 天里早已用完
		if b := wireDomain(t, resp, "burnt.example.com").Budget; b == nil || b.ExhaustHours != nil || b.RemainingPct > 0 {
			t.Errorf("%s：burnt 已用完，不给多久用完：%s", w, budgetText(b))
		}
		// 最近 3 天燃烧率 0.44（< 1），不在烧
		if b := wireDomain(t, resp, "busy.example.com").Budget; b == nil || b.ExhaustHours != nil {
			t.Errorf("%s：busy 没在烧，多久用完应为空：%s", w, budgetText(b))
		}
		// 7 天剩 50%，最近 3 天燃烧率 2：168 小时 × 50% ÷ 2 = 42 小时
		if b := wireDomain(t, resp, "burning.example.com").Budget; b == nil || b.ExhaustHours == nil || math.Abs(*b.ExhaustHours-42) > 0.01 {
			t.Errorf("%s：burning 42 小时后用完：%s", w, budgetText(b))
		}
	}
}

// 目标窗口里没有请求的入口：错误预算是空（不是 100%），不进平均预算与「预算最紧的」
func TestDomains_NoRequestsHasNoBudget(t *testing.T) {
	for _, w := range slomodel.Windows {
		resp := domainsOnWire(t, devLikeSource(), w)
		quiet := wireDomain(t, resp, "quiet.example.com")
		if quiet.ErrorBudgetRemaining != nil || quiet.Budget != nil || quiet.Status != statusUnknown {
			t.Errorf("%s：没有请求的入口预算 %s、%+v、状态 %s，want null / 没有 / unknown", w, numText(quiet.ErrorBudgetRemaining), quiet.Budget, quiet.Status)
		}
		if resp.Summary.NoData != 1 {
			t.Errorf("%s：没有请求的入口 %d 个，want 1", w, resp.Summary.NoData)
		}
		if b := resp.Summary.TightestBudget; b == nil || b.Host != "burnt.example.com" {
			t.Errorf("%s：预算最紧的是 burnt：%+v", w, b)
		}
		if a := resp.Summary.AvgErrorBudget; a == nil || *a > 50 {
			t.Errorf("%s：平均预算只算有请求的三个（不把空的当 100）：%s", w, numText(a))
		}
	}
}

// 目标窗口这一轮没采到：不按查看窗口顶替，达标与否、预算都是未知
func TestDomains_TargetWindowNotCollected(t *testing.T) {
	src := devLikeSource("1h", "6h", "24h", "3d") // 没有 7d
	resp := domainsOnWire(t, src, "24h")
	for _, d := range resp.Domains {
		if d.Status != statusUnknown || d.ErrorBudgetRemaining != nil || d.Budget != nil {
			t.Errorf("%s：目标窗口没采到，应为未知：状态 %s 预算 %s %+v", d.Domain, d.Status, numText(d.ErrorBudgetRemaining), d.Budget)
		}
	}
	if resp.Summary.Passing != 0 || resp.Summary.TightestBudget != nil {
		t.Errorf("目标窗口没采到时汇总不判达标、不出预算最紧：%+v", resp.Summary)
	}
}

// 改目标时能选的每个滚动窗口，Agent 都有同样长的一档（否则选了就永远判不了）
func TestTargetWindowOptionsHaveWindow(t *testing.T) {
	for _, days := range model.SLOWindowOptions {
		if _, ok := slomodel.TargetWindow(days); !ok {
			t.Errorf("目标窗口 %d 天没有对应的预先算好的一档", days)
		}
	}
}

// 同一份数：页面的汇总与给总览、AI 用的 Summary 一样，不随查看窗口变
func TestSummary_SameAsDomainsSummary(t *testing.T) {
	src := devLikeSource()
	sum, err := Summary(context.Background(), src, "c1")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range slomodel.Windows {
		resp, err := Domains(context.Background(), src, "c1", w, Environments{})
		if err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(resp.Summary)
		b, _ := json.Marshal(sum)
		if string(a) != string(b) {
			t.Errorf("%s 查看窗口的汇总与 Summary 不同：\n%s\n%s", w, a, b)
		}
	}
	if sum.Judged != 3 || sum.Passing != 2 || sum.NoData != 1 || sum.WindowDays != 7 {
		t.Errorf("汇总：%+v", sum)
	}
}
