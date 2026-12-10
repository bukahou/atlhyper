package command

import "testing"

// 按一段绝对时间、指定格宽取曲线：服务曲线、调用关系曲线、入口错误率曲线、探测分桶
func TestHistorySeriesParams_Validate(t *testing.T) {
	day := TimeWindow{StartTime: "2026-01-01T00:00:00Z", EndTime: "2026-01-02T00:00:00Z"}
	sixDays := TimeWindow{StartTime: "2026-01-01T00:00:00Z", EndTime: "2026-01-07T00:00:00Z"}
	traces := []struct {
		name string
		p    QueryTracesParams
		ok   bool
	}{
		{"service_series 指定格宽", QueryTracesParams{SubAction: TraceServiceSeries, Service: "a", TimeWindow: day, StepSeconds: 300}, true},
		{"service_series 格宽不是整分钟", QueryTracesParams{SubAction: TraceServiceSeries, Service: "a", TimeWindow: day, StepSeconds: 90}, false},
		{"service_series 格太多", QueryTracesParams{SubAction: TraceServiceSeries, Service: "a", TimeWindow: sixDays, StepSeconds: 60}, false},
		{"service_series 格宽要配起止", QueryTracesParams{SubAction: TraceServiceSeries, Service: "a", TimeWindow: TimeWindow{Since: "1h"}, StepSeconds: 60}, false},
		{"edge_series", QueryTracesParams{SubAction: TraceEdgeSeries, Namespace: "shop", TimeWindow: day, StepSeconds: 300}, true},
		{"edge_series 缺起止", QueryTracesParams{SubAction: TraceEdgeSeries, TimeWindow: TimeWindow{Since: "1h"}, StepSeconds: 60}, false},
		{"edge_series 缺格宽", QueryTracesParams{SubAction: TraceEdgeSeries, TimeWindow: day}, false},
		{"别的子动作不收格宽", QueryTracesParams{SubAction: TraceTopology, TimeWindow: day, StepSeconds: 300}, false},
	}
	for _, c := range traces {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%s：%v", c.name, err)
		}
	}
	metrics := []struct {
		name string
		p    QueryMetricsParams
		ok   bool
	}{
		{"ingress_series", QueryMetricsParams{SubAction: MetricsIngressSeries, StartTime: day.StartTime, EndTime: day.EndTime, StepSeconds: 300}, true},
		{"ingress_series 缺起止", QueryMetricsParams{SubAction: MetricsIngressSeries, Since: "1h", StepSeconds: 60}, false},
		{"ingress_series 格太多", QueryMetricsParams{SubAction: MetricsIngressSeries, StartTime: sixDays.StartTime, EndTime: sixDays.EndTime, StepSeconds: 60}, false},
	}
	for _, c := range metrics {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%s：%v", c.name, err)
		}
	}
	probes := []struct {
		name string
		p    QueryProbesParams
		ok   bool
	}{
		{"series 按起止", QueryProbesParams{SubAction: ProbesSeries, Host: "shop.example.com", BucketSeconds: 300, TimeWindow: day}, true},
		{"series 按起止格太多", QueryProbesParams{SubAction: ProbesSeries, Host: "shop.example.com", BucketSeconds: 60, TimeWindow: day}, false},
	}
	for _, c := range probes {
		if err := c.p.Validate(); (err == nil) != c.ok {
			t.Errorf("%s：%v", c.name, err)
		}
	}
	if !RecordsHistory(ActionQueryTraces, SourceAI) || RecordsHistory(ActionQueryMetrics, SourceWeb) {
		t.Error("Web 发起的遥测查询不写指令历史，AI 发起的写")
	}
}
