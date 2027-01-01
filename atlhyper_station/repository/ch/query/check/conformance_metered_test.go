package check

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/model/apm"
)

func meteredService(names ...string) *apm.ServiceConformance {
	s := &apm.ServiceConformance{Namespace: "shop", Name: "checkout", Environment: "prod"}
	for _, n := range names {
		s.Metrics = append(s.Metrics, apm.ConformanceMetric{Name: n, Type: apm.MetricTypeHistogram})
	}
	return s
}

// 按接口对：两边都有的才算；新旧两个名字都报的不加两遍
func TestAttachMetered(t *testing.T) {
	client := &querytest.CannedRows{ByText: map[string][][]any{
		"otel_metrics_histogram": {
			{"checkout", "shop", "prod", "http.server.request.duration", "/orders", int64(900)},
			{"checkout", "shop", "prod", "http.server.duration", "/orders", int64(890)},
			{"checkout", "shop", "prod", "http.server.request.duration", "/orders/{id}", int64(100)},
			{"checkout", "shop", "prod", "http.server.request.duration", "/static/*", int64(5000)},
			{"checkout", "shop", "", "http.server.request.duration", "/orders", int64(7)},
		},
		"otel_traces": {
			{"checkout", "shop", "prod", "/orders", int64(88)},
			{"checkout", "shop", "prod", "/orders/{id}", int64(12)},
		},
	}}
	s := meteredService(apm.RequestDurationMetrics...)
	key := conformanceKey{"shop", "checkout", "prod"}
	(&conformanceRepository{client: client}).attachMetered(context.Background(), querytest.TestHour, querytest.TestHour.Add(15*time.Minute), map[conformanceKey]*apm.ServiceConformance{key: s}, nil)
	if s.Metered == nil || *s.Metered != (apm.MeteredRequests{Requests: 1000, Spans: 100}) {
		t.Fatalf("对出来的：%+v", s.Metered)
	}
	if len(client.Queries) != 2 || !strings.Contains(client.Queries[0], "toInt64(max(Count)) - toInt64(min(Count))") || !strings.Contains(client.Queries[0], "StartTimeUnix") {
		t.Errorf("查了 %d 条：%v", len(client.Queries), client.Queries)
	}
	for _, q := range client.Queries {
		if !strings.Contains(q, ">= ?") || !strings.Contains(q, "LIMIT 5000") || strings.Count(q, "?") != len(client.Args[0]) {
			t.Errorf("要有时间范围与上限，占位符与参数一样多：\n%s", q)
		}
	}
}

// 没报请求指标的不查；查不到只是没有这一样
func TestAttachMetered_Quiet(t *testing.T) {
	client := &querytest.CannedRows{}
	s := meteredService("go.goroutine.count")
	byKey := map[conformanceKey]*apm.ServiceConformance{{"shop", "checkout", "prod"}: s}
	(&conformanceRepository{client: client}).attachMetered(context.Background(), querytest.TestHour, querytest.TestHour.Add(time.Minute), byKey, nil)
	if len(client.Queries) != 0 || s.Metered != nil {
		t.Errorf("没报请求指标却查了 %d 条", len(client.Queries))
	}
	client.Fail, byKey[conformanceKey{"shop", "checkout", "prod"}] = errors.New("连不上"), meteredService(apm.RequestDurationMetrics[0])
	(&conformanceRepository{client: client}).attachMetered(context.Background(), querytest.TestHour, querytest.TestHour.Add(time.Minute), byKey, nil)
	if byKey[conformanceKey{"shop", "checkout", "prod"}].Metered != nil {
		t.Error("查不到的不能有数")
	}
}
