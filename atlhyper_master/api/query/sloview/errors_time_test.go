package sloview

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

var errorsNow = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// 一个入口（shop.example.com → shop/web）、目标窗口 7 天；另有一个不相干的后端
func errorsSource() *fakeSource {
	cur7d := []slomodel.IngressSLO{
		{ServiceKey: "shop/web", DisplayName: "shop.example.com", TotalRequests: 9783, TotalErrors: 574},
		{ServiceKey: "other/web", DisplayName: "other.example.com", TotalRequests: 100, TotalErrors: 40},
	}
	cur24h := []slomodel.IngressSLO{{ServiceKey: "shop/web", DisplayName: "shop.example.com", TotalRequests: 1200, TotalErrors: 7}}
	return &fakeSource{
		otel: &cluster.OTelSnapshot{SLOWindows: map[string]*slomodel.SLOWindowData{
			"7d": {Current: cur7d, History: []slomodel.SLOHistoryPoint{
				{Timestamp: at("2026-11-29T06:00:00Z"), ServiceKey: "shop/web", TotalRequests: 50, ClientErrors: 10},
				{Timestamp: at("2026-12-03T18:00:00Z"), ServiceKey: "shop/web", TotalRequests: 3000, TotalErrors: 569, ClientErrors: 2, ErrorRate: 18.97},
				{Timestamp: at("2026-12-04T06:00:00Z"), ServiceKey: "shop/web", TotalRequests: 4000, TotalErrors: 5, ClientErrors: 3, ErrorRate: 0.13},
				{Timestamp: at("2026-12-04T06:00:00Z"), ServiceKey: "other/web", TotalRequests: 100, TotalErrors: 40},
				{Timestamp: at("2026-12-06T06:00:00Z"), ServiceKey: "shop/web", TotalRequests: 2733},
			}},
			"24h": {Current: cur24h, History: []slomodel.SLOHistoryPoint{
				{Timestamp: at("2026-12-06T03:00:00Z"), ServiceKey: "shop/web", TotalRequests: 600, TotalErrors: 7},
			}},
		}},
		targets: []model.SLOTargetResponse{{Host: "shop.example.com", AvailabilityTarget: 99, P95LatencyTarget: 300, WindowDays: 7}},
	}
}

func noTraces(string, string) (string, bool) { return "", false }

// 查看窗口就是目标窗口：各格的 5xx 相加等于表里目标窗口的坏请求数；最多的一格排在 peaks 第一；格从第一个（不完整的）格到现在
func TestErrorsOverTime_SumsToTargetBad(t *testing.T) {
	got, err := errorsOverTime(context.Background(), errorsSource(), "c1", "shop.example.com", "7d", noTraces, errorsNow)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Collected || got.Window != "7d" || got.StepSeconds != 6*3600 {
		t.Fatalf("窗口 / 格宽：%+v", got)
	}
	if got.From != "2026-11-29T10:00:00Z" || got.To != "2026-12-06T10:00:00Z" {
		t.Errorf("这段时间的起止：%s – %s", got.From, got.To)
	}
	if n := len(got.Buckets); n != 29 {
		t.Fatalf("7 天每 6 小时一格，连同两头不完整的：%d 格", n)
	}
	first, last := got.Buckets[0], got.Buckets[len(got.Buckets)-1]
	if first.From != "2026-11-29T06:00:00Z" || last.From != "2026-12-06T06:00:00Z" || last.To != "2026-12-06T10:00:00Z" {
		t.Errorf("第一格 %s，最后一格 %s – %s（结尾是现在）", first.From, last.From, last.To)
	}
	var sum5, sum4 int64
	for _, b := range got.Buckets {
		sum5 += b.Errors5xx
		sum4 += b.Errors4xx
	}
	if sum5 != 574 || got.Total5xx != 574 || sum4 != 15 || got.Total4xx != 15 {
		t.Errorf("5xx 相加 %d（总 %d）、4xx 相加 %d（总 %d），want 574 / 15（不相干的后端不算）", sum5, got.Total5xx, sum4, got.Total4xx)
	}
	if got.Target.Bad == nil || *got.Target.Bad != 574 || !got.Target.SameWindow || got.Target.WindowDays != 7 || got.Target.Window != "7d" {
		t.Errorf("目标窗口：%+v", got.Target)
	}
	if len(got.Peaks) != 2 || got.Peaks[0].From != "2026-12-03T18:00:00Z" || got.Peaks[0].Errors5xx != 569 || got.Peaks[0].SharePct != 99.1 {
		t.Errorf("最多的几格：%+v", got.Peaks)
	}
	if len(got.Backends) != 1 || got.Backends[0].Service != "web" || got.Backends[0].Namespace != "shop" || got.Backends[0].HasTraces || got.Backends[0].Errors5xx != 574 {
		t.Errorf("背后的服务：%+v", got.Backends)
	}
}

// 查看窗口与目标窗口不同：格按查看窗口那一档（24 小时每小时一格），目标窗口的坏请求数照给、写明不是同一段
func TestErrorsOverTime_ViewWindowDiffers(t *testing.T) {
	got, err := errorsOverTime(context.Background(), errorsSource(), "c1", "shop.example.com", "24h", noTraces, errorsNow)
	if err != nil {
		t.Fatal(err)
	}
	if got.StepSeconds != 3600 || len(got.Buckets) != 24 || got.Total5xx != 7 {
		t.Errorf("24 小时：格宽 %d、%d 格、5xx %d", got.StepSeconds, len(got.Buckets), got.Total5xx)
	}
	if got.Target.SameWindow || got.Target.Bad == nil || *got.Target.Bad != 574 {
		t.Errorf("目标窗口（7 天）的坏请求数照给：%+v", got.Target)
	}
}

// 有请求、没有 5xx：格照给（全是 0），peaks 是空数组；这一档没采到时 collected = false、格是空数组（都不是 null）
func TestErrorsOverTime_NoErrorsAndNotCollected(t *testing.T) {
	src := errorsSource()
	src.otel.SLOWindows["1h"] = &slomodel.SLOWindowData{Current: []slomodel.IngressSLO{{ServiceKey: "shop/web", DisplayName: "shop.example.com", TotalRequests: 30}}, History: []slomodel.SLOHistoryPoint{{Timestamp: at("2026-12-06T09:30:00Z"), ServiceKey: "shop/web", TotalRequests: 30}}}
	got, err := errorsOverTime(context.Background(), src, "c1", "shop.example.com", "1h", noTraces, errorsNow)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Collected || got.Total5xx != 0 || got.Peaks == nil || len(got.Peaks) != 0 || len(got.Buckets) != 12 || got.Requests != 30 {
		t.Errorf("没有 5xx：%+v", got)
	}
	got, err = errorsOverTime(context.Background(), src, "c1", "shop.example.com", "6h", noTraces, errorsNow)
	if err != nil {
		t.Fatal(err)
	}
	if got.Collected || got.Buckets == nil || len(got.Buckets) != 0 || got.Peaks == nil {
		t.Errorf("没采到：%+v", got)
	}
}

// 背后的服务有链路数据时给链路里的名字（页面据此带着时间段跳到错误页、链路页）
func TestErrorsOverTime_TracedBackend(t *testing.T) {
	traced := func(ns, name string) (string, bool) {
		if ns == "shop" && name == "web" {
			return "shop-frontend", true
		}
		return "", false
	}
	got, err := errorsOverTime(context.Background(), errorsSource(), "c1", "shop.example.com", "7d", traced, errorsNow)
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Backends; len(b) != 1 || !b[0].HasTraces || b[0].TraceService != "shop-frontend" {
		t.Errorf("%+v", b)
	}
}
