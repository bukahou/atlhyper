package chain

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

// errorPoints 每分钟 60 个请求：开始前 8 分钟都成功，t0 起 20 分钟里每分钟 12 个失败，之后又都成功
func errorPoints() []apm.TimePoint {
	var out []apm.TimePoint
	for i := -8; i < 25; i++ {
		p := apm.TimePoint{Timestamp: t0.Add(time.Duration(i) * time.Minute), RPS: 1, SuccessRate: 1, P95Ms: 50}
		if i >= 0 && i < 20 {
			p.SuccessRate, p.ErrorCount = 0.8, 12
		}
		out = append(out, p)
	}
	return out
}

func phraseOf(list []model.Phrase, code string) *model.Phrase {
	for i := range list {
		if list[i].Code == code {
			return &list[i]
		}
	}
	return nil
}

// 错误率异常的服务：这一行画错误率；影响给失败的请求数与占比（只算出问题的那一段）；知道的写从多少升到多少；
// 有问题的与没发现异常的、说不准的分开
func TestBrief_ServiceErrorRate(t *testing.T) {
	svc, other, node := member("shop", "service", "checkout"), member("shop", "service", "cart"), member("", "node", "worker-1")
	d, now := oldIncident(svc, other, node)
	signals := []aiops.MemberSignal{{EntityKey: svc.EntityKey, Metric: aiops.MetricAPMHighErrorRate, FirstSeen: t0}}
	h := &fakeHistory{servicePoints: errorPoints()}
	c := Build(context.Background(), d, signals, nil, nil, now)
	WithHistory(context.Background(), c, d, h, nil, now)
	WithBrief(c, d, func(metric string) *model.ChainLine {
		if metric != model.ChainMetricServiceErrorRate {
			t.Errorf("线按画的那个指标找：%s", metric)
		}
		return &model.ChainLine{Value: 15, Unit: "percent", Basis: model.ChainLineBuiltin}
	})

	l := lane(c, "checkout")
	if l.Metric == nil || l.Metric.Key != model.ChainMetricServiceErrorRate || l.Metric.Unit != "percent" {
		t.Fatalf("错误率异常的服务画错误率：%+v", l.Metric)
	}
	if o := lane(c, "cart"); o.Metric == nil || o.Metric.Key != model.ChainMetricServiceP95 {
		t.Errorf("没有异常的服务照旧画 P95：%+v", o.Metric)
	}
	if l.Peak == nil || l.Peak.Value < 19.9 || l.Peak.Value > 20.1 {
		t.Errorf("起点之后最高的点：%+v", l.Peak)
	}
	if l.Health != model.ChainHealthProblem || lane(c, "cart").Health != model.ChainHealthQuiet || lane(c, "worker-1").Health != model.ChainHealthUnknown {
		t.Errorf("有问题 / 没发现异常 / 说不准：%s %s %s", l.Health, lane(c, "cart").Health, lane(c, "worker-1").Health)
	}
	b := c.Brief
	if b.FocusLane != l.Key || b.Line == nil || b.Line.Value != 15 {
		t.Errorf("侧卡画出问题的那一环与它的线：%+v", b)
	}
	req := phraseOf(b.Impact, insight.CodeIncidentImpactRequests)
	if req == nil || req.Params["count"] != int64(240) || req.Params["pct"] != 20.0 {
		t.Errorf("影响：20 分钟里每分钟 60 个请求失败 12 个：%+v", b.Impact)
	}
	known := phraseOf(b.Known, insight.CodeIncidentKnownErrorRate)
	if known == nil || known.Params["fromPct"] != 0.0 || known.Params["at"] != utc(t0) {
		t.Errorf("知道的：从多少升到多少、几点开始：%+v", b.Known)
	}
}

// 时延异常的服务：影响写时延最高多少、之前多少；没有请求失败时不说失败了几个
func TestBrief_ServiceLatency(t *testing.T) {
	svc := member("shop", "service", "checkout")
	d, now := oldIncident(svc)
	var pts []apm.TimePoint
	for i := -8; i < 20; i++ {
		p := apm.TimePoint{Timestamp: t0.Add(time.Duration(i) * time.Minute), RPS: 1, SuccessRate: 1, P95Ms: 180}
		if i >= 0 {
			p.P95Ms = 2400
		}
		pts = append(pts, p)
	}
	c := Build(context.Background(), d, []aiops.MemberSignal{{EntityKey: svc.EntityKey, Metric: aiops.MetricAPMP99Latency, FirstSeen: t0}}, nil, nil, now)
	WithHistory(context.Background(), c, d, &fakeHistory{servicePoints: pts}, nil, now)
	WithBrief(c, d, nil)
	if p := phraseOf(c.Brief.Impact, insight.CodeIncidentImpactLatency); p == nil || p.Params["toMs"] != 2400.0 || p.Params["fromMs"] != 180.0 {
		t.Errorf("时延：%+v", c.Brief.Impact)
	}
	if phraseOf(c.Brief.Impact, insight.CodeIncidentImpactRequests) != nil {
		t.Errorf("没有请求失败时不写失败几个：%+v", c.Brief.Impact)
	}
	if c.Brief.Line != nil {
		t.Errorf("没有线为 null：%+v", c.Brief.Line)
	}
}

// 进行中的：知道的写升到现在的值，不写最高的
func TestBrief_LiveUsesCurrent(t *testing.T) {
	svc := member("shop", "service", "checkout")
	d := detailOf(svc.EntityKey, svc)
	d.State, d.ResolvedAt, d.DurationS = aiops.StateIncident, nil, 0
	now := t0.Add(6 * time.Minute)
	pts := []apm.TimePoint{}
	for i := -8; i <= 6; i++ {
		p := apm.TimePoint{Timestamp: t0.Add(time.Duration(i) * time.Minute), RPS: 10, SuccessRate: 0.999}
		if i >= 0 {
			p.SuccessRate, p.ErrorCount = 0.7, 180
		}
		if i == 6 {
			p.SuccessRate = 0.88
		}
		pts = append(pts, p)
	}
	c := Build(context.Background(), d, []aiops.MemberSignal{{EntityKey: svc.EntityKey, Metric: model.ConditionMetrics[0].Key, FirstSeen: t0}}, nil, nil, now)
	WithHistory(context.Background(), c, d, &fakeHistory{servicePoints: pts}, nil, now)
	WithBrief(c, d, nil)
	p := phraseOf(c.Brief.Known, insight.CodeIncidentKnownErrorRate)
	if p == nil {
		t.Fatalf("知道的：%+v", c.Brief.Known)
	}
	if to := p.Params["toPct"].(float64); to < 11.9 || to > 12.1 {
		t.Errorf("进行中写现在的值：%v", to)
	}
}

// 进行中、但现在的值已经不比平时高：写最高的，不写「升到」一个更小的数；一直没有比平时高过时不写这一句
func TestBrief_LiveBackToUsual(t *testing.T) {
	svc := member("shop", "service", "checkout")
	d := detailOf(svc.EntityKey, svc)
	d.State, d.ResolvedAt, d.DurationS = aiops.StateWarning, nil, 0
	now := t0.Add(6 * time.Minute)
	known := func(peak float64) *model.Phrase {
		pts := []apm.TimePoint{}
		for i := -8; i <= 6; i++ {
			p := apm.TimePoint{Timestamp: t0.Add(time.Duration(i) * time.Minute), RPS: 1, SuccessRate: 1, P95Ms: 594}
			if i >= 0 {
				p.P95Ms = peak
			}
			if i >= 4 {
				p.P95Ms = 67
			}
			pts = append(pts, p)
		}
		c := Build(context.Background(), d, []aiops.MemberSignal{{EntityKey: svc.EntityKey, Metric: aiops.MetricAPMP99Latency, FirstSeen: t0}}, nil, nil, now)
		WithHistory(context.Background(), c, d, &fakeHistory{servicePoints: pts}, nil, now)
		WithBrief(c, d, nil)
		return phraseOf(c.Brief.Known, insight.CodeIncidentKnownLatency)
	}
	if p := known(4090); p == nil || p.Params["fromMs"] != 594.0 || p.Params["toMs"] != 4090.0 {
		t.Errorf("落回来之后写最高的：%+v", p)
	}
	if p := known(500); p != nil {
		t.Errorf("没有比平时高过，不说升到多少：%+v", p)
	}
}

// 取不到曲线：影响与知道的都空着，不编；侧卡仍指着出问题的那一环（页面写取不到的原因）
func TestBrief_NoSeries(t *testing.T) {
	svc := member("shop", "service", "checkout")
	d, now := oldIncident(svc)
	c := Build(context.Background(), d, []aiops.MemberSignal{{EntityKey: svc.EntityKey, Metric: aiops.MetricAPMHighErrorRate, FirstSeen: t0}}, nil, nil, now)
	WithHistory(context.Background(), c, d, &fakeHistory{}, nil, now)
	WithBrief(c, d, func(string) *model.ChainLine { t.Error("没有曲线时不找线"); return nil })
	if b := c.Brief; len(b.Impact) != 0 || len(b.Known) != 0 || b.FocusLane != c.Lanes[0].Key || b.Impact == nil || b.Known == nil {
		t.Errorf("取不到时：%+v", b)
	}
}

// 开始前不久的发布：点名的那一次带上前后的镜像标签与早多久，知道的里也说一句
func TestBrief_SuspectDeploy(t *testing.T) {
	svc := member("shop", "service", "checkout")
	d, now := oldIncident(svc)
	c := Build(context.Background(), d, []aiops.MemberSignal{{EntityKey: svc.EntityKey, Metric: aiops.MetricAPMHighErrorRate, FirstSeen: t0}}, nil, nil, now)
	onset := t0
	WithChanges(c, []model.ChangeItem{{ID: "1", At: utc(t0.Add(-2 * time.Minute)), Kind: changes.KindRollout, Entity: model.ChangeEntity{Key: "shop/deployment/checkout", Kind: "deployment", Namespace: "shop", Name: "checkout"},
		Detail: []byte(`{"images":[{"container":"app","from":"registry.example.com/shop/checkout:3.5.5-aaa1111","to":"registry.example.com/shop/checkout:3.5.6-abc1234"}]}`)}}, &onset, t0, "shop", time.Time{}, nil, nil)
	WithBrief(c, d, nil)
	s := c.Brief.Suspect
	if s == nil || s.Name != "checkout" || s.From != "3.5.5-aaa1111" || s.To != "3.5.6-abc1234" || s.BeforeSeconds != 120 {
		t.Fatalf("先看这次发布：%+v", s)
	}
	if p := phraseOf(c.Brief.Known, insight.CodeIncidentKnownDeploy); p == nil || p.Params["to"] != "3.5.6-abc1234" || p.Params["name"] != "checkout" {
		t.Errorf("知道的里说这次发布：%+v", c.Brief.Known)
	}
}

// 从外面打不开的：影响写失败了几次；外部一行画的是打开要多久，看不出打不开，侧卡不画
func TestBrief_ExternalProbe(t *testing.T) {
	d := detailOf("shop/ingress/web", member("shop", "ingress", "web"))
	d.Detector = &aiops.IncidentDetector{Key: "external_unreachable", Target: "shop.example.com"}
	c := Build(context.Background(), d, nil, nil, nil, t0.Add(time.Hour))
	ext := model.ChainLane{Key: "lane-ext", Type: "external", Entity: model.ChainEntity{Name: "shop.example.com", Host: "shop.example.com"}, Metric: &model.ChainMetric{Key: model.ChainMetricExternalTotal, Unit: "ms"},
		Values: make([]*float64, len(c.Timestamps)), Role: model.ChainRolePropagated, Status: "ok", OnsetIndex: new(int), ProbeFailures: 3}
	c.Lanes = append([]model.ChainLane{ext}, c.Lanes...)
	WithBrief(c, d, nil)
	if c.Brief.FocusLane != "" {
		t.Errorf("侧卡不画打开要多久：%q", c.Brief.FocusLane)
	}
	if p := phraseOf(c.Brief.Impact, insight.CodeIncidentImpactProbe); p == nil || p.Params["host"] != "shop.example.com" || p.Params["count"] != 3 {
		t.Errorf("影响：%+v", c.Brief.Impact)
	}
}

// 发现得比发生晚：尖峰落在起点前一格时照样算最高；更早的不算（那是平时的起伏）
func TestLanePeak_CountsTheCellJustBeforeOnset(t *testing.T) {
	v := func(xs ...float64) []*float64 {
		out := make([]*float64, len(xs))
		for i := range xs {
			out[i] = &xs[i]
		}
		return out
	}
	times := []string{"t0", "t1", "t2", "t3", "t4"}
	onset := 3
	lane := func(values []*float64, at *int) *model.ChainLane {
		return &model.ChainLane{Metric: &model.ChainMetric{Unit: "percent"}, Values: values, OnsetIndex: at}
	}
	if p := lanePeak(lane(v(0, 0, 60, 0, 0), &onset), times); p == nil || p.Value != 60 || p.At != "t2" {
		t.Errorf("前一格的尖峰该算：%+v", p)
	}
	if p := lanePeak(lane(v(0, 90, 5, 20, 10), &onset), times); p == nil || p.Value != 20 || p.At != "t3" {
		t.Errorf("更早的不算：%+v", p)
	}
	first := 0
	if p := lanePeak(lane(v(30, 10), &first), times[:2]); p == nil || p.Value != 30 {
		t.Errorf("起点就是第一格：%+v", p)
	}
}
