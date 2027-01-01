package sloview

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// countSource 一个域名、一个后端：目标 99.9% / 7 天，各档窗口的读数按给的来
func countSource(windows map[string]slomodel.IngressSLO) multiBackendSource {
	snap := &cluster.OTelSnapshot{SLOWindows: map[string]*slomodel.SLOWindowData{}}
	for w, ing := range windows {
		snap.SLOWindows[w] = &slomodel.SLOWindowData{Current: []slomodel.IngressSLO{ing}}
	}
	return multiBackendSource{
		fakeSource: &fakeSource{otel: snap, targets: []model.SLOTargetResponse{{Host: "shop.example.com", AvailabilityTarget: 99.9, P95LatencyTarget: 300, WindowDays: 7}}},
		domain:     "shop.example.com", backends: []string{"shop/gateway"},
	}
}

// 燃烧率按次数与十进制目标判：目标 99.9%、一小时 100,000 次错 1,439 / 1,440 / 1,441 次，分别是 14.39 / 14.4 / 14.41 倍；
// 严格大于 14.4 才告警（恰好 14.4 是正常，浮点里 100 − 99.9 不是 0.1，算出来会略大于 14.4）
func TestBurnRate_CountsAgainstDecimalThreshold(t *testing.T) {
	for _, c := range []struct {
		bad    int64
		rate   float64
		status string
	}{{1439, 14.39, "good"}, {1440, 14.4, "good"}, {1441, 14.41, "crit"}} {
		src := countSource(map[string]slomodel.IngressSLO{
			"1h": ingressOf("shop/gateway", 100000, c.bad, 50),
			"7d": ingressOf("shop/gateway", 100000, c.bad, 50),
		})
		resp, err := Domains(context.Background(), src, "c1", "24h", Environments{})
		if err != nil {
			t.Fatal(err)
		}
		d := domainOf(t, resp, "shop.example.com")
		for name, b := range map[string]*model.SLOBudget{"入口": d.Budget, "后端": d.Services[0].Budget} {
			if r, ok := burnOf(t, b, "1h"); !ok || r.Rate != c.rate || r.Status != c.status {
				t.Errorf("%s 错 %d：%+v，want %v / %s", name, c.bad, r, c.rate, c.status)
			}
		}
	}
}

// 目标期按次数判达没达标：20,000,000 次错 20,001 次（允许 20,000 次）是没达标，
// 即使 Agent 给的成功率四舍五入后显示 99.9%；恰好错 20,000 次是达标（阳性对照）
func TestTargetStatus_CountsNotRoundedSuccessRate(t *testing.T) {
	for _, c := range []struct {
		bad    int64
		status string
	}{{20001, statusCritical}, {20000, statusHealthy}} {
		ing := ingressOf("shop/gateway", 20000000, c.bad, 50)
		ing.SuccessRate = 99.9 // Agent 四舍五入到两位
		resp, err := Domains(context.Background(), countSource(map[string]slomodel.IngressSLO{"7d": ing}), "c1", "24h", Environments{})
		if err != nil {
			t.Fatal(err)
		}
		d := domainOf(t, resp, "shop.example.com")
		if d.Services[0].Status != c.status || d.Status != c.status {
			t.Errorf("错 %d：后端 %s、入口 %s，want %s", c.bad, d.Services[0].Status, d.Status, c.status)
		}
	}
}

// 对照：错误数比请求数还多（数据不一致）照旧判没达标、燃烧率照旧算；没有请求的一档燃烧率为 0
func TestBurnRate_InconsistentAndZeroCounts(t *testing.T) {
	src := countSource(map[string]slomodel.IngressSLO{
		"1h": ingressOf("shop/gateway", 100, 150, 50),
		"6h": {ServiceKey: "shop/gateway"},
		"7d": ingressOf("shop/gateway", 100, 150, 50),
	})
	resp, err := Domains(context.Background(), src, "c1", "24h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	d := domainOf(t, resp, "shop.example.com")
	if d.Status != statusCritical {
		t.Errorf("错误数多于请求数：%s", d.Status)
	}
	if r, ok := burnOf(t, d.Budget, "1h"); !ok || r.Rate != 999 || r.Status != "crit" {
		t.Errorf("一小时：%+v", r)
	}
	if r, ok := burnOf(t, d.Budget, "6h"); !ok || r.Rate != 0 || r.Status != "good" {
		t.Errorf("没有请求的一档：%+v", r)
	}
}
