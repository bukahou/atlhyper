package probe

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
	"AtlHyper/model_v3/probe"
)

// captureExporter 记下导出的内容
type captureExporter struct{ got []metricdata.ResourceMetrics }

func (c *captureExporter) Temporality(sdkmetric.InstrumentKind) metricdata.Temporality {
	return metricdata.DeltaTemporality
}
func (c *captureExporter) Aggregation(k sdkmetric.InstrumentKind) sdkmetric.Aggregation {
	return sdkmetric.DefaultAggregationSelector(k)
}
func (c *captureExporter) Export(_ context.Context, rm *metricdata.ResourceMetrics) error {
	c.got = append(c.got, *rm)
	return nil
}
func (c *captureExporter) ForceFlush(context.Context) error { return nil }
func (c *captureExporter) Shutdown(context.Context) error   { return nil }

// points 一次导出里某个指标的全部数据点（属性写成 map）
func points(rm metricdata.ResourceMetrics, name string) []map[string]string {
	var out []map[string]string
	attrs := func(set attribute.Set) map[string]string {
		m := map[string]string{}
		for _, kv := range set.ToSlice() {
			m[string(kv.Key)] = kv.Value.Emit()
		}
		return m
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name != name {
				continue
			}
			switch d := m.Data.(type) {
			case metricdata.Gauge[float64]:
				for _, p := range d.DataPoints {
					out = append(out, attrs(p.Attributes))
				}
			case metricdata.Gauge[int64]:
				for _, p := range d.DataPoints {
					out = append(out, attrs(p.Attributes))
				}
			case metricdata.Sum[int64]:
				for _, p := range d.DataPoints {
					out = append(out, attrs(p.Attributes))
				}
			}
		}
	}
	return out
}

func TestOTLPEmitter(t *testing.T) {
	exp := &captureExporter{}
	e, err := newOTLPEmitter(exp, "cluster-1")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ok := Result{Host: "shop.example.com", Path: "/", At: at, StatusCode: 200, TotalMs: 180,
		Phases: probe.Phases{DNS: 12, Connect: 38, TLS: 54, TTFB: 76}, CertNotAfter: at.Add(62 * 24 * time.Hour)}
	fail := Result{Host: "api.example.com", Path: "/healthz", At: at, ErrorType: probe.ErrorDNS, TotalMs: 3, Phases: probe.Phases{DNS: 3}}
	if err := e.Emit(context.Background(), []Result{ok, fail}); err != nil {
		t.Fatal(err)
	}
	rm := exp.got[0]
	res := map[string]string{}
	for _, kv := range rm.Resource.Attributes() {
		res[string(kv.Key)] = kv.Value.Emit()
	}
	if res["service.name"] != query.ProbeServiceName || res[query.ProbeResourceCluster] != "cluster-1" {
		t.Errorf("资源属性：%v", res)
	}
	status := points(rm, query.ProbeMetricStatus)
	if len(status) != 2 {
		t.Fatalf("每次探测一条结果：%v", status)
	}
	for _, s := range status {
		switch s[query.ProbeAttrHost] {
		case "shop.example.com":
			if s[query.ProbeAttrStatusClass] != "2xx" || s[query.ProbeAttrStatusCode] != "200" || s[query.ProbeAttrErrorType] != "" {
				t.Errorf("打开的那次：%v", s)
			}
		case "api.example.com":
			if s[query.ProbeAttrErrorType] != probe.ErrorDNS || s[query.ProbeAttrStatusClass] != "" {
				t.Errorf("失败的那次：%v", s)
			}
		}
	}
	if d := points(rm, query.ProbeMetricDuration); len(d) != 5+2 {
		t.Errorf("打开的那次五段、失败的那次只记走到的段与总耗时：%d", len(d))
	}
	if c := points(rm, query.ProbeMetricCertLeft); len(c) != 1 || c[0][query.ProbeAttrCertTarget] != "shop.example.com" {
		t.Errorf("证书：%v", c)
	}
	if er := points(rm, query.ProbeMetricError); len(er) != 1 {
		t.Errorf("失败计数：%v", er)
	}

	// 增量：下一轮只导出这一轮记下的
	if err := e.Emit(context.Background(), []Result{{Host: "static.example.com", Path: "/", At: at, StatusCode: 200, TotalMs: 40}}); err != nil {
		t.Fatal(err)
	}
	if s := points(exp.got[1], query.ProbeMetricStatus); len(s) != 1 || s[0][query.ProbeAttrHost] != "static.example.com" {
		t.Errorf("上一轮的域名不重发：%v", s)
	}
}

func TestStatusClass(t *testing.T) {
	for code, want := range map[int]string{200: "2xx", 302: "3xx", 503: "5xx", 0: "", 999: ""} {
		if statusClass(code) != want {
			t.Errorf("%d：%q", code, statusClass(code))
		}
	}
}
