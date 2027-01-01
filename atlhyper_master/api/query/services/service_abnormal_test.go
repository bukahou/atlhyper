package services

import (
	"os"
	"regexp"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 只列判为异常的、分数高的在前，值换成显示单位（链路错误率从比例换成百分比）
func TestAbnormalMetrics(t *testing.T) {
	b := &aiops.EntityBaseline{Anomalies: []*aiops.AnomalyResult{
		{MetricName: "apm_rps", CurrentValue: 12, Baseline: 11, IsAnomaly: false},
		{MetricName: "apm_p99_latency", CurrentValue: 900, Baseline: 120, Score: 0.6, IsAnomaly: true},
		{MetricName: "apm_error_rate", CurrentValue: 0.05, Baseline: 0.001, Score: 0.9, IsAnomaly: true},
	}}
	got := abnormalMetrics(b)
	if len(got) != 2 || got[0].Metric != "apm_error_rate" || got[0].Unit != "pct" || got[0].Current != 5 || got[1].Unit != "ms" {
		t.Errorf("%+v", got)
	}
	if out := abnormalMetrics(nil); out == nil || len(out) != 0 {
		t.Error("没有基线时为空数组")
	}
}

// 平时的范围：基线 ± 3σ（与引擎判异常同一个阈值），下限不低于 0，换成显示单位；还在学习的标出来；按指标名排序
func TestMetricRanges(t *testing.T) {
	b := &aiops.EntityBaseline{States: []*aiops.BaselineState{
		{MetricName: "apm_p99_latency", EMA: 100, Variance: 400, Count: 500},    // σ = 20 → 40–160
		{MetricName: "apm_error_rate", EMA: 0.01, Variance: 0.0001, Count: 500}, // 比例：σ = 0.01 → 0–4%
		{MetricName: "apm_rps", EMA: 5, Variance: 1, Count: 30},                 // 还在学
		nil,
	}}
	got := metricRanges(b)
	if len(got) != 3 || got[0].Metric != "apm_error_rate" || got[1].Metric != "apm_p99_latency" || got[2].Metric != "apm_rps" {
		t.Fatalf("按指标名排序：%+v", got)
	}
	if e := got[0]; e.Unit != "pct" || e.Baseline != 1 || e.Low != 0 || e.High != 4 || e.Learning {
		t.Errorf("错误率换成百分比、下限不低于 0：%+v", e)
	}
	if l := got[1]; l.Unit != "ms" || l.Low != 40 || l.High != 160 {
		t.Errorf("延迟 ± 3σ：%+v", l)
	}
	if r := got[2]; !r.Learning || r.Samples != 30 || r.LearnAfter != aiops.ColdStartMinCount {
		t.Errorf("还在学习：%+v", r)
	}
	if out := metricRanges(nil); out == nil || len(out) != 0 {
		t.Error("没有基线时为空数组")
	}
}

// 平时的范围与方案的成功条件同一个算法（aiops.UsualRangeOf）：σ 有下限，基线从没波动过时范围不收成一条线
func TestMetricRanges_SigmaFloor(t *testing.T) {
	b := &aiops.EntityBaseline{States: []*aiops.BaselineState{
		{MetricName: "apm_p99_latency", EMA: 100, Variance: 0, Count: 500}, // σ 取 5 → 85–115
	}}
	got := metricRanges(b)
	if len(got) != 1 || got[0].Low != 85 || got[0].High != 115 {
		t.Errorf("σ 至少取平时值的 5%%：%+v", got)
	}
}

// 请求量常常远小于 1 次/秒（几分钟一个请求），按两位小数会写成 0、读成「没有流量」：按有效数字留
func TestMetricRanges_SmallRPS(t *testing.T) {
	b := &aiops.EntityBaseline{
		States:    []*aiops.BaselineState{{MetricName: "apm_rps", EMA: 0.00222, Variance: 0, Count: 742}}, // σ 取 5% → 0.00189–0.00255
		Anomalies: []*aiops.AnomalyResult{{MetricName: "apm_rps", CurrentValue: 0.0311, Baseline: 0.00222, Score: 0.9, IsAnomaly: true}},
	}
	r := metricRanges(b)
	if len(r) != 1 || r[0].Baseline != 0.00222 || r[0].Low != 0.00189 || r[0].High != 0.00255 {
		t.Errorf("请求量按三位有效数字：%+v", r)
	}
	a := abnormalMetrics(b)
	if len(a) != 1 || a[0].Current != 0.0311 || a[0].Baseline != 0.00222 {
		t.Errorf("异常里的请求量同样按有效数字：%+v", a)
	}
}

// 页面给「不在平时范围里」的指标写的叫法，每一个都是指标表里有的（不会产生的指标不留叫法）
func TestAbnormalMetricLabels_Registered(t *testing.T) {
	block := regexp.MustCompile(`(?s)\n {6}metrics: \{\n(.*?)\n {6}\}`)
	key := regexp.MustCompile(`(?m)^ +(\w+): "`)
	for _, lang := range []string{"zh", "ja", "en"} {
		src, err := os.ReadFile("../../../../atlhyper_web/src/i18n/locales/ui-services-" + lang + ".ts")
		if err != nil {
			t.Fatal(err)
		}
		found := block.FindSubmatch(src)
		if found == nil {
			t.Fatalf("%s：找不到指标的叫法", lang)
		}
		keys := key.FindAllSubmatch(found[1], -1)
		if len(keys) < 5 {
			t.Fatalf("%s：只找到 %d 个叫法", lang, len(keys))
		}
		for _, k := range keys {
			if name := string(k[1]); aiops.MetricLabel(name) == name {
				t.Errorf("%s：%s 不在指标表里", lang, name)
			}
		}
	}
}
