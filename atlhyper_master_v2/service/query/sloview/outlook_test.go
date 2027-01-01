package sloview

import (
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
)

// judged 一个判过的入口：目标 99.9%、300 毫秒、7 天
func judged(status string, total, bad int64, p95 int, budget *model.SLOBudget) *model.DomainSLOResponseV2 {
	return &model.DomainSLOResponseV2{
		Domain: "shop.example.com", Status: status, TargetWindowCollected: true, Budget: budget,
		TargetSummary: &model.SLOMetrics{TotalRequests: total, BadRequests: bad, P95Latency: p95},
		Target:        &model.SLOTargetSpec{Availability: 99.9, P95Latency: 300, WindowDays: 7},
	}
}

// 照现在的速度多久用完：没在烧、会用完、已经用完、没有数据各说各的，⛔ 不能都写成「没有」
func TestOutlook_SaysEachCaseApart(t *testing.T) {
	hours := 3.2
	pace := []slo.BurnRateWindow{{Window: "1h", Rate: 0.4}, {Window: "3d", Rate: 0.4}} // 7 天的目标按 3 天那一档估
	entry := func(b *model.SLOBudget) *model.DomainSLOResponseV2 { return judged(statusHealthy, 10000, 4, 120, b) }
	missing := entry(nil)
	missing.TargetWindowCollected, missing.TargetSummary = false, nil
	quiet := entry(nil)
	quiet.TargetSummary = nil
	for name, c := range map[string]struct {
		d    *model.DomainSLOResponseV2
		want model.SLOOutlook
	}{
		"没在烧":      {entry(&model.SLOBudget{RemainingPct: 60, AllowedEvents: 10, ConsumedEvents: 4, BurnRates: pace}), model.SLOOutlook{Code: model.SLOOutlookLasts, Left: 6, Tone: model.ToneWarn}},
		"照现在会用完":   {entry(&model.SLOBudget{RemainingPct: 60, AllowedEvents: 10, ConsumedEvents: 4, BurnRates: pace, ExhaustHours: &hours}), model.SLOOutlook{Code: model.SLOOutlookExhausts, Left: 6, Seconds: 11520, Tone: model.ToneWarn}},
		"用完了还多错几次": {entry(&model.SLOBudget{RemainingPct: -50, AllowedEvents: 10, ConsumedEvents: 15, BurnRates: pace}), model.SLOOutlook{Code: model.SLOOutlookExhausted, Over: 5, Tone: model.ToneCrit}},
		"刚好用完":     {entry(&model.SLOBudget{RemainingPct: 0, AllowedEvents: 10, ConsumedEvents: 10, BurnRates: pace}), model.SLOOutlook{Code: model.SLOOutlookExhausted, Tone: model.ToneCrit}},
		"一次都不能错":   {entry(&model.SLOBudget{RemainingPct: 100, BurnRates: pace}), model.SLOOutlook{Code: model.SLOOutlookNoRoom, Tone: model.ToneOK}},
		"没读到快慢":    {entry(&model.SLOBudget{RemainingPct: 60, AllowedEvents: 10, ConsumedEvents: 4, BurnRates: pace[:1]}), model.SLOOutlook{Code: model.SLOOutlookPaceUnknown, Left: 6, Tone: model.ToneWarn}},
		"数据还太少":    {entry(nil), model.SLOOutlook{Code: model.SLOOutlookTooEarly, Tone: model.ToneUnknown}},
		"没有请求":     {quiet, model.SLOOutlook{Code: model.SLOOutlookNoRequests, Tone: model.ToneUnknown}},
		"没读到目标窗口":  {missing, model.SLOOutlook{Code: model.SLOOutlookNotCollected, Tone: model.ToneUnknown}},
	} {
		if got := outlookOf(c.d); got != c.want {
			t.Errorf("%s：%+v，want %+v", name, got, c.want)
		}
	}
}

// 哪一项没达标与状态同一个判法：可用性按次数（四舍五入后一样也算），P95 估的只认能证明的下限；两项都在目标内时说是哪个后端
func TestMissed_SameRuleAsStatus(t *testing.T) {
	both := []string{model.SLOMissedAvailability, model.SLOMissedLatency}
	estimated := judged(statusCritical, 1000, 50, 900, nil)
	estimated.TargetSummary.P95Estimated, estimated.TargetSummary.P95Floor = true, 250
	split := judged(statusWarning, 10000, 0, 120, nil)
	split.Services = []model.ServiceSLO{{ServiceName: "web", Status: statusHealthy}, {ServiceName: "api", Status: statusWarning}}
	for name, c := range map[string]struct {
		d        *model.DomainSLOResponseV2
		missed   []string
		backends []string
	}{
		"都达标":        {judged(statusHealthy, 10000, 1, 120, nil), nil, nil},
		"错 20001 次":  {judged(statusCritical, 20000000, 20001, 120, nil), both[:1], nil},
		"两项都没":       {judged(statusCritical, 1000, 50, 900, nil), both, nil},
		"只是慢":        {judged(statusWarning, 1000, 0, 301, nil), both[1:], nil},
		"P95 是估的不认":  {estimated, both[:1], nil},
		"还不下结论":      {judged(statusUnknown, 60, 1, 900, nil), nil, nil},
		"合起来没事、一个没达": {split, nil, []string{"api"}},
	} {
		missed, backends := missedOf(c.d)
		if missed == nil || backends == nil || !slices.Equal(missed, c.missed) || !slices.Equal(backends, c.backends) {
			t.Errorf("%s：%v %v", name, missed, backends)
		}
	}
}

// 出错的大半来自一个后端时才点名；只有一个后端、各占一半、没有出错时不说
func TestErrorsFrom(t *testing.T) {
	svc := func(name string, bad int64) model.ServiceSLO {
		return model.ServiceSLO{Namespace: "shop", ServiceName: name, TargetSummary: &model.SLOMetrics{TotalRequests: 1000, BadRequests: bad}}
	}
	quiet := model.ServiceSLO{Namespace: "shop", ServiceName: "idle"}
	if got := errorsFrom([]model.ServiceSLO{svc("web", 1), svc("api", 11), quiet}); got == nil || got.Namespace != "shop" || got.Service != "api" || got.Pct != 91.7 {
		t.Errorf("大半来自 api：%+v", got)
	}
	for name, services := range map[string][]model.ServiceSLO{"只有一个": {svc("web", 9)}, "各一半": {svc("web", 5), svc("api", 5)}, "没有出错": {svc("web", 0), svc("api", 0)}} {
		if got := errorsFrom(services); got != nil {
			t.Errorf("%s：%+v", name, got)
		}
	}
}

func TestDescribe_LowTraffic(t *testing.T) {
	few, many := judged(statusHealthy, 99, 0, 120, nil), judged(statusHealthy, 100, 0, 120, nil)
	describe(few)
	describe(many)
	if !few.LowTraffic || many.LowTraffic {
		t.Errorf("99 个 %v，100 个 %v", few.LowTraffic, many.LowTraffic)
	}
}

func TestLeftTone(t *testing.T) {
	for pct, want := range map[float64]model.Tone{100: model.ToneOK, 70: model.ToneOK, 69.9: model.ToneWarn, 30: model.ToneWarn, 29.9: model.ToneCrit, -100: model.ToneCrit} {
		if got := leftTone(pct); got != want {
			t.Errorf("还剩 %v%%：%s，want %s", pct, got, want)
		}
	}
}
