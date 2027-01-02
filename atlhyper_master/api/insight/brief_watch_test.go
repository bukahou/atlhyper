package insight

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model/slo"
)

func below(host, status string, availability, left float64) model.DomainSLOResponseV2 {
	return model.DomainSLOResponseV2{Domain: host, Status: status, ErrorBudgetRemaining: &left, TargetSummary: &model.SLOMetrics{Availability: availability}, Target: &model.SLOTargetSpec{Availability: 99, WindowDays: 7}}
}

func anomaly(typ, namespace, name, signal string) *aiops.EntityRisk {
	return &aiops.EntityRisk{EntityType: typ, Namespace: namespace, Name: name, Signals: []aiops.RiskSignal{{Metric: signal}}}
}

func noteCodes(it model.BriefWatchItem) []string {
	out := []string{}
	for _, n := range it.Notes {
		out = append(out, n.Code)
	}
	return out
}

func TestWatch_NamesAnomaliesAndIngresses(t *testing.T) {
	s := calm()
	s.sig.EntryHosts = map[string]string{slo.ServiceKey("shop", "web-80"): "shop.example.com"}
	s.risk = &aiops.ClusterRisk{AnomalyCount: 4, Anomalies: []*aiops.EntityRisk{anomaly("service", "shop", "checkout", aiops.MetricAPMHighP99Latency), anomaly("ingress", "shop", "web-80", "error_rate"), {EntityType: "node", Name: "node-2", Signals: []aiops.RiskSignal{{Metric: "cpu_usage", Value: 71, Normal: 20}}}}}
	s.slo = &model.SLOSummary{Total: 5, Judged: 5, Passing: 1}
	s.domains = []model.DomainSLOResponseV2{below("ok.example.com", "healthy", 100, 90), below("tight.example.com", "warning", 99.2, 12), below("shop.example.com", "critical", 95.6, -100), below("api.example.com", "critical", 98.014, -40)}
	s.domains[1].TargetSummary.P95Latency, s.domains[1].Target.P95Latency = 420, 300
	w := s.brief(t).Calm.Watch
	names := []string{}
	for _, it := range w.Items {
		names = append(names, it.Type+":"+it.Host+it.Name)
	}
	// 现在不对劲的在前，再是没达标的（最差的在前）；同一个入口合成一条
	if want := []string{"service:checkout", "ingress:shop.example.comweb-80", "node:node-2", "ingress:api.example.com", "ingress:tight.example.com"}; !slices.Equal(names, want) {
		t.Fatalf("先后与合并：%v", names)
	}
	if c := noteCodes(w.Items[1]); !slices.Equal(c, []string{phrases.CodeWatchAnomaly, phrases.CodeWatchSLOBelow}) || w.Items[1].Notes[1].Params["availability"] != 95.6 || w.Items[1].Notes[1].Params["target"] != 99.0 {
		t.Errorf("合成一条的两句：%+v", w.Items[1])
	}
	// 信号给类型（页面按它写成人话），⛔ 不给引擎内部的指标名
	if w.Items[0].Notes[0].Params["signal"] != aiops.SignalAPMLatency || w.Items[3].Notes[0].Params["availability"] != 98.01 {
		t.Errorf("怎么了：%+v %+v", w.Items[0], w.Items[3])
	}
	// 引擎只点名风险最高的几个：其余给个数
	if w.More != 1 || len(w.Missing) != 0 || w.Outdated {
		t.Errorf("没列出来的：%+v", w)
	}
}

// 没达标的是哪一样就说哪一样：可用率、延迟，两样都没达标的两句；可用率四舍五入后和目标一样、其实失败得多了的，说错误预算用完了
func TestWatch_SaysWhichTargetIsMissed(t *testing.T) {
	domain := func(host, status string, availability float64, p95 int, left float64) model.DomainSLOResponseV2 {
		d := below(host, status, availability, left)
		d.TargetSummary.P95Latency, d.Target.P95Latency = p95, 300
		return d
	}
	s := calm()
	s.slo = &model.SLOSummary{Total: 4, Judged: 4}
	s.domains = []model.DomainSLOResponseV2{domain("both.example.com", "critical", 95, 900, -100), domain("edge.example.com", "critical", 99, 120, -3), domain("slow.example.com", "warning", 100, 1840, 100)}
	got := map[string][]model.Phrase{}
	for _, it := range s.brief(t).Calm.Watch.Items {
		got[it.Host] = it.Notes
	}
	for host, want := range map[string][]string{"slow.example.com": {phrases.CodeWatchSLOSlow}, "both.example.com": {phrases.CodeWatchSLOBelow, phrases.CodeWatchSLOSlow}, "edge.example.com": {phrases.CodeWatchSLOBudget}} {
		if c := noteCodes(model.BriefWatchItem{Notes: got[host]}); !slices.Equal(c, want) {
			t.Errorf("%s 写的 %v，要写 %v", host, c, want)
		}
	}
	if p := got["slow.example.com"][0].Params; p["p95Ms"] != 1840 || p["targetMs"] != 300 || p["overMs"] != 1540 {
		t.Errorf("差多少：%v", p)
	}

	// 耗时只分很少几档的入口：P95 是估的，分档本身证明不了超了目标时不写慢；证明得了的照写
	guessed := &s.domains[2]
	guessed.TargetSummary.P95Estimated = true
	for floor, want := range map[int][]string{0: nil, 1200: {phrases.CodeWatchSLOSlow}} {
		guessed.TargetSummary.P95Floor = floor
		if c := noteCodes(model.BriefWatchItem{Notes: sloNotes(guessed)}); !slices.Equal(c, want) {
			t.Errorf("估出来的 P95，确定不低于 %d 毫秒：写的 %v，要写 %v", floor, c, want)
		}
	}
}

// 运行时的几项写出是哪一项、现在多少、平时多少，不笼统说「运行时异常」
func TestWatch_RuntimeSaysWhichAndHowMuch(t *testing.T) {
	s := calm()
	risk := func(name, metric string, now, usual float64) *aiops.EntityRisk {
		return &aiops.EntityRisk{EntityType: "service", Namespace: "shop", Name: name, Signals: []aiops.RiskSignal{{Metric: metric, Value: now, Normal: usual}}}
	}
	s.risk = &aiops.ClusterRisk{AnomalyCount: 3, Anomalies: []*aiops.EntityRisk{risk("a", aiops.MetricRuntimeGoroutines, 1240, 301.6), risk("b", aiops.MetricRuntimeHeapBytes, 9e8, 2.5e8), risk("c", "db_pool_saturated", 2, 1)}}
	want := []model.Phrase{model.NewPhrase(phrases.CodeWatchGoroutines, map[string]any{"now": 1240, "usual": 302}), model.NewPhrase(phrases.CodeWatchHeap, map[string]any{"nowBytes": 9e8, "usualBytes": 2.5e8}), model.NewPhrase(phrases.CodeWatchPool, map[string]any{"count": 2})}
	for i, it := range s.brief(t).Calm.Watch.Items {
		if len(it.Notes) != 1 || !reflect.DeepEqual(it.Notes[0], want[i]) {
			t.Errorf("%s：写的 %+v，要写 %+v", it.Name, it.Notes, want[i])
		}
	}
}

// 警告日志比平时多说得出是哪一项，列出来；同时还有别的说得出来的，写别的那一项（哪怕警告日志的分数更高）
func TestWatch_LogWarningsNamedLast(t *testing.T) {
	for name, c := range map[string]struct {
		metrics []string
		want    string
	}{
		"只有警告日志":         {[]string{"log_warn_count"}, aiops.SignalLogWarnings},
		"警告日志分数高，错误日志也多": {[]string{"log_warn_count", "log_error_count"}, aiops.SignalLogErrors},
		"还有一项说不出是什么":     {[]string{"something_new", "log_warn_count"}, aiops.SignalLogWarnings},
	} {
		logs := &aiops.EntityRisk{EntityType: "logs", Namespace: "_cluster", Name: "global"}
		for _, metric := range c.metrics {
			logs.Signals = append(logs.Signals, aiops.RiskSignal{Metric: metric, Value: 300, Normal: 20})
		}
		s := calm()
		s.risk = &aiops.ClusterRisk{AnomalyCount: 1, Anomalies: []*aiops.EntityRisk{logs}}
		items := s.brief(t).Calm.Watch.Items
		if len(items) != 1 || len(items[0].Notes) != 1 || items[0].Notes[0].Code != phrases.CodeWatchAnomaly || items[0].Notes[0].Params["signal"] != c.want {
			t.Errorf("%s：列的 %+v，要写 %s", name, items, c.want)
		}
	}
}

// 节点写出是哪一项、现在多少、平时多少；说不出是哪一项的、比平时低的不列
func TestWatch_NodeSaysWhichAndHowMuch(t *testing.T) {
	signal := func(metric string, now, usual float64) aiops.RiskSignal {
		return aiops.RiskSignal{Metric: metric, Value: now, Normal: usual}
	}
	memoryLine, _ := aiops.AbsoluteThreshold("memory_usage")
	usage := func(metric string, now, usual float64) model.Phrase {
		return model.NewPhrase(phrases.CodeWatchNodeUsage, map[string]any{"nodeMetric": metric, "nowPct": now, "usualPct": usual})
	}
	for name, c := range map[string]struct {
		signals []aiops.RiskSignal
		want    *model.Phrase
	}{
		"CPU 用量": {[]aiops.RiskSignal{signal("cpu_usage", 71.26, 20.04)}, ptr(usage("cpu_usage", 71.3, 20))},
		"等磁盘的时间": {[]aiops.RiskSignal{signal("psi_io", 35, 2)}, ptr(usage("psi_io", 35, 2))},
		"平时还没学出来，过了固定的那条线": {[]aiops.RiskSignal{signal("memory_usage", 93, memoryLine)}, ptr(model.NewPhrase(phrases.CodeWatchNodeUsageHigh, map[string]any{"nodeMetric": "memory_usage", "nowPct": 93.0}))},
		"节点自己报告的状态":        {[]aiops.RiskSignal{signal("disk_pressure", 1, 0)}, ptr(model.NewPhrase(phrases.CodeWatchNodeCondition, map[string]any{"condition": "DiskPressure"}))},
		"比平时低的往后看下一项":      {[]aiops.RiskSignal{signal("cpu_usage", 3, 40), signal("disk_usage", 80, 60)}, ptr(usage("disk_usage", 80, 60))},
		"只有比平时低的":          {[]aiops.RiskSignal{signal("cpu_usage", 3, 40)}, nil},
		"看不出多了多少":          {[]aiops.RiskSignal{signal("psi_memory", 0.02, 0)}, nil},
		"说不出是哪一项":          {[]aiops.RiskSignal{signal("something_new", 3, 1)}, nil},
		"没带信号":             {nil, nil},
	} {
		s := calm()
		s.risk = &aiops.ClusterRisk{AnomalyCount: 1, Anomalies: []*aiops.EntityRisk{{EntityType: "node", Name: "node-1", Signals: c.signals}}}
		b := s.brief(t)
		items := b.Calm.Watch.Items
		if scope := b.Body[0]; (scope.Code == phrases.CodeBriefScopeExcept) != (c.want != nil) {
			t.Errorf("%s：上面说的几处不太一样要和下面列的对得上：%+v", name, scope)
		}
		if c.want == nil {
			if len(items) != 0 {
				t.Errorf("%s：不该列出来：%+v", name, items)
			}
		} else if len(items) != 1 || !reflect.DeepEqual(items[0].Notes, []model.Phrase{*c.want}) {
			t.Errorf("%s：写的 %+v，要写 %+v", name, items, *c.want)
		}
	}
}

// 内存一直贴着上限的：写哪个容器、多久了、上限多少、还差多少、在不在涨；排在异常信号前面；多于两个的写一共几个
func TestWatch_MemoryNearLimit(t *testing.T) {
	near := func(name string, rising bool) aiops.MemoryNearLimit {
		return aiops.MemoryNearLimit{Type: "deployment", Namespace: "shop", Name: name, Container: "app", LimitBytes: 1 << 30, NowBytes: 1<<30 - 31<<20, LeftBytes: 31 << 20,
			UsedPct: 97.4, Since: briefNow.Add(-17*time.Hour - 40*time.Minute), Rising: rising}
	}
	s := calm()
	s.risk = &aiops.ClusterRisk{AnomalyCount: 1, Anomalies: []*aiops.EntityRisk{anomaly("service", "shop", "checkout", aiops.MetricAPMHighP99Latency)}}
	s.nearLimit = []aiops.MemoryNearLimit{near("orders", true), near("web", false)}
	w := s.brief(t).Calm.Watch
	if len(w.Items) != 3 || w.Items[0].Name != "orders" || w.Items[2].Name != "checkout" || w.More != 0 {
		t.Fatalf("%+v", w)
	}
	want := map[string]any{"container": "app", "usedPct": 97.0, "forSeconds": 17 * 3600, "limitBytes": int64(1 << 30), "leftBytes": int64(31 << 20)}
	if n := w.Items[0].Notes; len(n) != 1 || n[0].Code != phrases.CodeWatchMemoryRising || !reflect.DeepEqual(n[0].Params, want) {
		t.Errorf("还在涨的：%+v", n)
	}
	if c := noteCodes(w.Items[1]); !slices.Equal(c, []string{phrases.CodeWatchMemoryNear}) {
		t.Errorf("平着的：%v", c)
	}
	s.nearLimit = append(s.nearLimit, near("api", false), near("mail", false))
	w = s.brief(t).Calm.Watch
	if c := noteCodes(w.Items[1]); len(w.Items) != 3 || !slices.Equal(c, []string{phrases.CodeWatchMemoryNear, phrases.CodeWatchMemoryMore}) || w.Items[1].Notes[1].Params["count"] != 4 {
		t.Errorf("四个的只列两个，写一共几个：%+v", w.Items)
	}
}

func TestWatch_AtMostFive(t *testing.T) {
	s := calm()
	s.slo = &model.SLOSummary{Judged: 7}
	for _, h := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		s.domains = append(s.domains, below(h+".example.com", "critical", 90, -100))
	}
	if w := s.brief(t).Calm.Watch; len(w.Items) != 5 || w.More != 2 {
		t.Errorf("最多 5 条：%d %d", len(w.Items), w.More)
	}
}

// 没取到与没有分开；数据不是现在的也标出来
func TestWatch_MissingIsNotNone(t *testing.T) {
	w := calm().brief(t).Calm.Watch
	if w.Items == nil || len(w.Items) != 0 || w.Missing == nil || len(w.Missing) != 0 || w.Outdated {
		t.Errorf("都取到、没有要看的：%+v", w)
	}
	s := calm()
	s.risk, s.riskErr = nil, errors.New("engine down")
	s.slo, s.domainsErr = &model.SLOSummary{Judged: 2, Passing: 1}, errors.New("busy")
	if w := s.brief(t).Calm.Watch; !slices.Equal(w.Missing, []string{model.BriefPartRisk, model.BriefPartSLO}) {
		t.Errorf("没取到的：%+v", w)
	}
	s = calm()
	s.fresh = freshness(model.FreshnessLive, model.FreshnessStale)
	if w := s.brief(t).Calm.Watch; !w.Outdated {
		t.Errorf("监控断了：%+v", w)
	}
}
