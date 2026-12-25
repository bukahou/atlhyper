package insight

import (
	"errors"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/slo"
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
	s.risk = &aiops.ClusterRisk{AnomalyCount: 4, Anomalies: []*aiops.EntityRisk{anomaly("service", "shop", "checkout", aiops.MetricAPMHighP99Latency), anomaly("ingress", "shop", "web-80", "error_rate"), {EntityType: "node", Name: "node-2"}}}
	s.slo = &model.SLOSummary{Total: 5, Judged: 5, Passing: 1}
	s.domains = []model.DomainSLOResponseV2{below("ok.example.com", "healthy", 100, 90), below("tight.example.com", "warning", 99.2, 12), below("shop.example.com", "critical", 95.6, -100), below("api.example.com", "critical", 98.014, -40)}
	w := s.brief(t).Calm.Watch
	names := []string{}
	for _, it := range w.Items {
		names = append(names, it.Type+":"+it.Host+it.Name)
	}
	// 现在不对劲的在前，再是没达标的（最差的在前）；同一个入口合成一条
	if want := []string{"service:checkout", "ingress:shop.example.comweb-80", "node:node-2", "ingress:api.example.com", "ingress:tight.example.com"}; !slices.Equal(names, want) {
		t.Fatalf("先后与合并：%v", names)
	}
	if c := noteCodes(w.Items[1]); !slices.Equal(c, []string{CodeWatchAnomaly, CodeWatchSLOBelow}) || w.Items[1].Notes[1].Params["availability"] != 95.6 || w.Items[1].Notes[1].Params["target"] != 99.0 {
		t.Errorf("合成一条的两句：%+v", w.Items[1])
	}
	// 信号给类型（页面按它写成人话），⛔ 不给引擎内部的指标名；没带信号的也有说法
	if w.Items[0].Notes[0].Params["signal"] != aiops.SignalAPMLatency || w.Items[2].Notes[0].Params["signal"] != aiops.SignalOther || w.Items[3].Notes[0].Params["availability"] != 98.01 {
		t.Errorf("怎么了：%+v %+v", w.Items[0], w.Items[3])
	}
	if c := noteCodes(w.Items[4]); !slices.Equal(c, []string{CodeWatchSLOBudget}) {
		t.Errorf("可用率还够的说预算：%v", c)
	}
	// 引擎只点名风险最高的几个：其余给个数
	if w.More != 1 || len(w.Missing) != 0 || w.Outdated {
		t.Errorf("没列出来的：%+v", w)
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
