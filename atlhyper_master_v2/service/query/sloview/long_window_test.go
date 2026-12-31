package sloview

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/slo"
	"AtlHyper/model_v3/history"
	slomodel "AtlHyper/model_v3/slo"
)

// longSource 快照之外另有主控存着的各小时；reads 是问了几次
type longSource struct {
	windowSource
	history *slo.EntryHistory
	cells   []slo.EntryCell // 它是照哪些合的
	to      time.Time
	err     error
	reads   *int
}

func (l longSource) GetSLOEntryHistory(context.Context, string) (*slo.EntryHistory, error) {
	*l.reads++
	return l.history, l.err
}

// siteHour 一个后端一小时：requests 个里 errors 个 5xx，都在 100–300 毫秒那一格
func siteHour(backend, host string, requests, errors int64) history.SiteHour {
	return history.SiteHour{Backend: backend, Hosts: []string{host}, Requests: requests, Errors: errors,
		Latency: &history.SiteLatency{Bounds: []float64{100, 300, 1200}, Counts: []uint64{0, uint64(requests), 0, 0}}}
}

// windowOf 同一份各小时按 Agent 的算法加成一档（请求数、5xx、延迟桶各自相加）
func windowOf(cells []slo.EntryCell, from, to time.Time) *slomodel.SLOWindowData {
	out := &slomodel.SLOWindowData{Coverage: &slomodel.SLOWindowCoverage{IdleBackends: []string{}, FirstAt: &from, LastAt: &to}}
	at := map[string]int{}
	for _, c := range cells {
		if c.At < from.Unix() || c.At >= to.Unix() {
			continue
		}
		for _, h := range c.Sites {
			i, ok := at[h.Backend]
			if !ok {
				i = len(out.Current)
				at[h.Backend] = i
				out.Current = append(out.Current, slomodel.IngressSLO{ServiceKey: h.Backend, DisplayName: h.Hosts[0],
					LatencyBuckets: []slomodel.LatencyBucket{{LE: 100}, {LE: 300}, {LE: 1200}, {LE: 1200, Inf: true}}, LatencyCoarse: true})
			}
			c := &out.Current[i]
			c.TotalRequests, c.TotalErrors = c.TotalRequests+h.Requests, c.TotalErrors+h.Errors
			c.LatencyBuckets[1].Count += h.Requests
		}
	}
	for i := range out.Current {
		c := &out.Current[i]
		c.SuccessRate = float64(int64(float64(c.TotalRequests-c.TotalErrors)/float64(c.TotalRequests)*10000+0.5)) / 100
		c.ErrorRate = float64(int64(float64(c.TotalErrors)/float64(c.TotalRequests)*10000+0.5)) / 100
		c.RPS = float64(c.TotalRequests) / to.Sub(from).Seconds()
		c.P95Ms = 290
	}
	return out
}

// longWorld days 天的各小时：稳的一直没有错，坏的错 3%，静的没有请求；快照的几档由同一份加出来
func longWorld(days int, targetDays int, now time.Time) longSource {
	to := now.UTC().Truncate(time.Hour)
	var cells []slo.EntryCell
	for at := to.Add(-time.Duration(days) * day); at.Before(to); at = at.Add(time.Hour) {
		cells = append(cells, slo.EntryCell{At: at.Unix(), Hours: 1, Sites: []history.SiteHour{
			siteHour("good/web", "good.example.com", 500, 0), siteHour("bad/web", "bad.example.com", 100, 3)}})
	}
	src := devLikeSource()
	for _, w := range slomodel.Windows {
		src.otel.SLOWindows[w] = windowOf(cells, to.Add(-min(slomodel.WindowDuration(w), time.Duration(days)*day)), to)
		src.otel.SLOWindows[w].Coverage.IdleBackends = []string{"quiet/web"}
	}
	src.routes = map[string]string{"good.example.com": "good/web", "bad.example.com": "bad/web", "quiet.example.com": "quiet/web"}
	src.targets = nil
	for host := range src.routes {
		src.targets = append(src.targets, model.SLOTargetResponse{Host: host, AvailabilityTarget: 99, P95LatencyTarget: 300, WindowDays: targetDays})
	}
	hoursFrom, _ := slo.EntryHistoryRange(to)
	for len(cells) > 0 && cells[0].At < hoursFrom.Unix() {
		cells = cells[1:]
	}
	return longSource{windowSource: src, history: slo.NewEntryHistory(to, cells, nil), cells: cells, to: to, reads: new(int)}
}

func domains(t *testing.T, src Source, window string) *model.SLODomainsResponseV2 {
	t.Helper()
	resp, err := Domains(context.Background(), src, "c1", window, Environments{})
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// 只有 7 天数据时，按 30 天、90 天判与按 7 天判是同一个结论、同一份读数与预算；另写明只有 7 天的数据
func TestLongWindow_SameVerdictOnSameData(t *testing.T) {
	week := domains(t, longWorld(7, 7, time.Now()), "7d")
	for _, days := range []int{30, 90} {
		long := domains(t, longWorld(7, days, time.Now()), "7d")
		for _, d := range week.Domains {
			got := domainOf(t, long, d.Domain)
			if got.Status != d.Status || !got.TargetWindowCollected {
				t.Errorf("%s 按 %d 天判是 %s，按 7 天是 %s", d.Domain, days, got.Status, d.Status)
			}
			if d.TargetSummary != nil {
				got.TargetSummary.P95Latency, got.TargetSummary.P99Latency = d.TargetSummary.P95Latency, d.TargetSummary.P99Latency
				got.TargetSummary.RequestsPerSec = d.TargetSummary.RequestsPerSec // 只差 Agent 那边的取整
			}
			if a, b := asJSON(t, got.TargetSummary), asJSON(t, d.TargetSummary); a != b {
				t.Errorf("%s 的读数\n%s\n按 7 天\n%s", d.Domain, a, b)
			}
			if a, b := asJSON(t, got.ErrorBudgetRemaining), asJSON(t, d.ErrorBudgetRemaining); a != b {
				t.Errorf("%s 的预算 %s，按 7 天 %s", d.Domain, a, b)
			}
			if p := got.PartialData; p == nil || p.SpanSeconds != 7*86400 || p.Enough != (d.TargetSummary != nil) {
				t.Errorf("%s 要写明只有 7 天的数据：%+v", d.Domain, p)
			}
			if d.PartialData != nil {
				t.Errorf("%s 按 7 天是满的：%+v", d.Domain, d.PartialData)
			}
		}
		if q := domainOf(t, long, "quiet.example.com").TargetCoverage; q == nil || len(q.Missing) != 1 || q.Missing[0].Reason != model.SLOBackendZeroTraffic {
			t.Errorf("一直没有请求的后端有样本，不是没采到：%+v", q)
		}
	}
	if s := domainOf(t, week, "bad.example.com").Status; s != statusCritical {
		t.Fatalf("造的数据里坏的那个应没达标：%s", s)
	}
}

// 够 30 天就不提；差最近一两个小时没存下也算够
func TestLongWindow_FullData(t *testing.T) {
	src := longWorld(31, 30, time.Now())
	src.history = slo.NewEntryHistory(src.to.Add(2*time.Hour), src.cells, nil)
	for _, d := range domains(t, src, "24h").Domains {
		if d.PartialData != nil {
			t.Errorf("%s：%+v", d.Domain, d.PartialData)
		}
	}
	resp := domains(t, src, "30d")
	if resp.Window != "30d" || resp.HeldSeconds != nil {
		t.Errorf("看 30 天、存了 31 天：%s %v", resp.Window, resp.HeldSeconds)
	}
	if d := domainOf(t, resp, "bad.example.com"); d.Summary == nil || d.Summary.TotalRequests != 718*100 || d.Previous != nil || d.Coverage == nil || d.Coverage.Included != 1 {
		t.Errorf("这段时间的读数 %+v，上一段 %+v，纳入 %+v", d.Summary, d.Previous, d.Coverage)
	}
}

// 看 30 天、只存了 7 天：读数写明只有多久的；一点都没有时没有读数，⛔ 不拿最近 5 分钟顶
func TestLongWindow_ViewPartial(t *testing.T) {
	now := time.Now()
	src := longWorld(7, 7, now)
	resp := domains(t, src, "30d")
	from := now.UTC().Truncate(time.Hour).Add(-7 * day)
	if resp.HeldSeconds == nil || *resp.HeldSeconds != 7*86400 || resp.DataFrom == nil || !resp.DataFrom.Equal(from) {
		t.Errorf("只有 7 天的：%v %v", resp.HeldSeconds, resp.DataFrom)
	}
	if d := domainOf(t, resp, "good.example.com"); d.Summary == nil || d.Summary.TotalRequests != 84000 {
		t.Errorf("%+v", d.Summary)
	}
	src.history = slo.NewEntryHistory(now.Truncate(time.Hour), nil, nil)
	src.otel.SLOIngress = src.otel.SLOWindows["1h"].Current
	resp = domains(t, src, "30d")
	if d := domainOf(t, resp, "good.example.com"); d.Summary != nil || d.Status != statusHealthy {
		t.Errorf("还没有存着的：这段时间没有读数，达标照旧按 7 天判：%+v %s", d.Summary, d.Status)
	}
	if resp.HeldSeconds == nil || *resp.HeldSeconds != 0 || resp.DataFrom != nil {
		t.Errorf("一点都没有要写 0：%v %v", resp.HeldSeconds, resp.DataFrom)
	}
}

// 都是 7 天以内的：不去读存着的，结果与原来逐字一样
func TestLongWindow_ShortUntouched(t *testing.T) {
	src := longWorld(7, 7, time.Now())
	for _, w := range slomodel.Windows {
		if a, b := asJSON(t, domains(t, src, w)), asJSON(t, domains(t, src.windowSource, w)); a != b {
			t.Errorf("%s 变了：\n%s\n%s", w, a, b)
		}
	}
	if *src.reads != 0 {
		t.Errorf("读了 %d 次存着的", *src.reads)
	}
}

// 读不出来要报错，⛔ 不当成没有数据
func TestLongWindow_ReadFails(t *testing.T) {
	src := longWorld(7, 30, time.Now())
	src.err = errors.New("磁盘坏了")
	ctx := context.Background()
	if _, err := Domains(ctx, src, "c1", "24h", Environments{}); err == nil {
		t.Error("有按 30 天判的入口，读不出来应报错")
	}
	if _, err := History(ctx, src, "c1", "bad.example.com", "7d"); err == nil {
		t.Error("曲线读不出来应报错")
	}
	if _, err := ErrorsOverTime(ctx, src, "c1", "bad.example.com", "30d", noTraces); err == nil {
		t.Error("5xx 的分布读不出来应报错")
	}
}

// 换过后端的域名：按 30 天判时换之前的算在内；它的 5xx 分布、曲线也一样
func TestLongWindow_MovedHost(t *testing.T) {
	now := time.Now()
	src := longWorld(30, 30, now)
	to := now.UTC().Truncate(time.Hour)
	var cells []slo.EntryCell
	for at := to.Add(-30 * day); at.Before(to); at = at.Add(time.Hour) {
		site := siteHour("old/web", "bad.example.com", 100, 5)
		if !at.Before(to.Add(-5 * day)) {
			site = siteHour("bad/web", "bad.example.com", 100, 0)
		}
		cells = append(cells, slo.EntryCell{At: at.Unix(), Hours: 1, Sites: []history.SiteHour{site}})
	}
	src.history = slo.NewEntryHistory(to, cells, nil)
	const bad = 25 * 24 * 5
	d := domainOf(t, domains(t, src, "30d"), "bad.example.com")
	if d.TargetSummary == nil || d.TargetSummary.TotalRequests != 72000 || d.TargetSummary.BadRequests != bad || d.Status != statusCritical || len(d.Services) != 1 {
		t.Fatalf("%+v %s", d.TargetSummary, d.Status)
	}
	got, err := ErrorsOverTime(context.Background(), src, "c1", "bad.example.com", "30d", noTraces)
	if err != nil || got.Total5xx != bad || got.Target.Bad == nil || *got.Target.Bad != bad || !got.Target.SameWindow {
		t.Errorf("5xx 的分布与表里的坏请求数：%+v %v", got, err)
	}
	if len(got.Backends) != 1 || got.Backends[0].Namespace != "bad" {
		t.Errorf("背后的服务：%+v", got.Backends)
	}
}

// 5xx 的分布：一天一格，各格相加等于这段时间的坏请求数；没有数的日子不出格（不画成 0）
func TestLongWindow_ErrorsOverTime(t *testing.T) {
	src := longWorld(7, 30, time.Now())
	got, err := ErrorsOverTime(context.Background(), src, "c1", "bad.example.com", "90d", noTraces)
	if err != nil {
		t.Fatal(err)
	}
	if got.Window != "90d" || got.StepSeconds != 86400 || !got.Collected || got.Total5xx != 7*24*3 || got.Requests != 7*2400 {
		t.Errorf("%+v", got)
	}
	if n := len(got.Buckets); n != 7 && n != 8 {
		t.Errorf("只有 7 天的数，出了 %d 格", n)
	}
	if got.DataFrom == nil || got.Buckets[0].From > got.DataFrom.Format(time.RFC3339) {
		t.Errorf("从哪一刻起有数：%v，头一格 %+v", got.DataFrom, got.Buckets[0])
	}
}

// 预算曲线：一天一格，最后一点就是表里的剩余预算；按 30 天滚动
func TestLongWindow_BudgetCurve(t *testing.T) {
	src := longWorld(80, 30, time.Now())
	table := domainOf(t, domains(t, src, "30d"), "bad.example.com")
	got, err := History(context.Background(), src, "c1", "bad.example.com", "30d")
	if err != nil {
		t.Fatal(err)
	}
	if got.WindowDays != 30 || got.StepSeconds != 86400 || len(got.History) < 30 || len(got.History) > 32 {
		t.Fatalf("%d 天的目标、一格 %d 秒、%d 点", got.WindowDays, got.StepSeconds, len(got.History))
	}
	if last := got.History[len(got.History)-1]; table.ErrorBudgetRemaining == nil || last.ErrorBudget != *table.ErrorBudgetRemaining {
		t.Errorf("最后一点 %v，表里 %v", last.ErrorBudget, table.ErrorBudgetRemaining)
	}
	for _, p := range got.History {
		if p.ErrorBudget != -100 { // 一直错 3%，目标 99%：哪一天往回看 30 天都超支
			t.Errorf("%s 剩 %v", p.Timestamp, p.ErrorBudget)
		}
	}
	short, err := History(context.Background(), src, "c1", "good.example.com", "24h")
	if err != nil || short.StepSeconds != 21600 || len(short.History) < 4 {
		t.Errorf("看 24 小时时 6 小时一格：%+v %v", short, err)
	}
	week := longWorld(80, 7, time.Now())
	if long, err := History(context.Background(), week, "c1", "bad.example.com", "90d"); err != nil || long.StepSeconds != 86400 || len(long.History) < 80 {
		t.Errorf("目标 7 天、看 90 天：%d 点 %v", len(long.History), err)
	}
}

// 延迟与状态码的分布也由存着的给：平均没存，不写成 0；4xx、5xx 之外的合在一起
func TestLongWindow_Latency(t *testing.T) {
	src := longWorld(7, 7, time.Now())
	got, err := Latency(context.Background(), src, "c1", "bad.example.com", "30d", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalRequests != 16800 || got.AvgLatencyMs != nil || got.P95LatencyMs < 100 || got.P95LatencyMs > 300 || len(got.StatusCodes) != 2 || got.StatusCodes[0].Code != slomodel.StatusClassRest {
		t.Errorf("%+v", got)
	}
	src.otel.SLOWindows["7d"].Current[1].AvgMs = 123
	short, err := Latency(context.Background(), src, "c1", "bad.example.com", "7d", nil)
	if err != nil || short.AvgLatencyMs == nil || *short.AvgLatencyMs != 123 {
		t.Errorf("7 天照旧有平均：%+v %v", short.AvgLatencyMs, err)
	}
}

// 没有路由映射：一个后端一行，同一个域名的两个后端各看各的；看一个入口时按快照里的显示名认出两个后端
func TestLongWindow_NoRouteTable(t *testing.T) {
	src := longWorld(7, 7, time.Now())
	src.routes = nil
	hour := []history.SiteHour{siteHour("shop/a", "www.example.com", 10, 1), siteHour("shop/b", "www.example.com", 5, 0)}
	for i := range src.cells {
		src.cells[i].Sites = hour
	}
	src.history = slo.NewEntryHistory(src.to, src.cells, nil)
	for _, w := range slomodel.Windows {
		src.otel.SLOWindows[w] = windowOf(src.cells, src.to.Add(-slomodel.WindowDuration(w)), src.to)
	}
	got := map[string]int64{}
	for _, d := range domains(t, src, "30d").Domains {
		if d.Domain != "www.example.com" || d.Summary == nil {
			t.Fatalf("%+v", d)
		}
		got[d.Services[0].ServiceKey] = d.Summary.TotalRequests
	}
	if len(got) != 2 || got["shop/a"] != 1680 || got["shop/b"] != 840 {
		t.Errorf("两行各算各的：%v", got)
	}
	errs, err := ErrorsOverTime(context.Background(), src, "c1", "www.example.com", "30d", noTraces)
	if err != nil || errs.Requests != 2520 || errs.Total5xx != 168 || len(errs.Backends) != 2 {
		t.Errorf("一个入口是两个后端合起来的：%+v %v", errs, err)
	}
}
