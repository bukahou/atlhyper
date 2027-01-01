package probe

import (
	"AtlHyper/common/metricnames"
	"AtlHyper/common/selfresource"
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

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
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "")
	e, err := newOTLPEmitter(context.Background(), exp, "cluster-1",
		selfresource.Resolve(selfresource.Inputs{K8sNamespace: "atlhyper-qa", PodName: "agent-1", Version: "dev-0000000"}))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	ok := Result{Host: "shop.example.com", Scheme: probe.SchemeHTTPS, Path: "/", At: at, StatusCode: 200, TotalMs: 180, ContentType: "application/json",
		Phases: probe.Phases{DNS: 12, Connect: 38, TLS: 54, TTFB: 76}, CertNotAfter: at.Add(62 * 24 * time.Hour)}
	fail := Result{Host: "api.example.com", Scheme: probe.SchemeHTTP, Path: "/healthz", At: at, ErrorType: probe.ErrorDNS, TotalMs: 3, Phases: probe.Phases{DNS: 3}}
	if err := e.Emit(context.Background(), []Result{ok, fail}); err != nil {
		t.Fatal(err)
	}
	rm := exp.got[0]
	res := map[string]string{}
	for _, kv := range rm.Resource.Attributes() {
		res[string(kv.Key)] = kv.Value.Emit()
	}
	// 集群用标准的 k8s.cluster.name（不再写自定义的 atlhyper.cluster_id）；服务的命名空间、环境、版本、实例都报
	want := map[string]string{"service.name": metricnames.ProbeServiceName, "k8s.cluster.name": "cluster-1", "service.namespace": "atlhyper-qa",
		"deployment.environment.name": "qa", "service.version": "dev-0000000", "service.instance.id": "agent-1", "k8s.namespace.name": "atlhyper-qa"}
	for k, v := range want {
		if res[k] != v {
			t.Errorf("资源属性 %s = %q, want %q（%v）", k, res[k], v, res)
		}
	}
	if _, ok := res["atlhyper.cluster_id"]; ok {
		t.Errorf("不再写自定义的集群属性：%v", res)
	}
	status := points(rm, metricnames.ProbeMetricStatus)
	if len(status) != 2 {
		t.Fatalf("每次探测一条结果：%v", status)
	}
	for _, s := range status {
		switch s[metricnames.ProbeAttrHost] {
		case "shop.example.com":
			if s[metricnames.ProbeAttrScheme] != "https" || s[metricnames.ProbeAttrStatusClass] != "2xx" || s[metricnames.ProbeAttrStatusCode] != "200" || s[metricnames.ProbeAttrErrorType] != "" {
				t.Errorf("打开的那次：%v", s)
			}
			// 收到回应：两项回应头都带（回应里没有 Server 头时为空串，读时据此知道是「没有」而不是「没记下」）
			if server, has := s[metricnames.ProbeAttrServer]; !has || server != "" || s[metricnames.ProbeAttrContentType] != "application/json" {
				t.Errorf("回应头：%v", s)
			}
		case "api.example.com":
			if s[metricnames.ProbeAttrErrorType] != probe.ErrorDNS || s[metricnames.ProbeAttrStatusClass] != "" {
				t.Errorf("失败的那次：%v", s)
			}
			if _, has := s[metricnames.ProbeAttrServer]; has {
				t.Errorf("没收到回应不带回应头：%v", s)
			}
			if _, has := s[metricnames.ProbeAttrContentType]; has {
				t.Errorf("没收到回应不带回应头：%v", s)
			}
		}
	}
	if d := points(rm, metricnames.ProbeMetricDuration); len(d) != 5+2 {
		t.Errorf("打开的那次五段、失败的那次只记走到的段与总耗时：%d", len(d))
	}
	if c := points(rm, metricnames.ProbeMetricCertLeft); len(c) != 1 || c[0][metricnames.ProbeAttrCertTarget] != "shop.example.com" {
		t.Errorf("证书：%v", c)
	}
	if er := points(rm, metricnames.ProbeMetricError); len(er) != 1 {
		t.Errorf("失败计数：%v", er)
	}

	// 增量：下一轮只导出这一轮记下的
	if err := e.Emit(context.Background(), []Result{{Host: "static.example.com", Path: "/", At: at, StatusCode: 200, TotalMs: 40}}); err != nil {
		t.Fatal(err)
	}
	if s := points(exp.got[1], metricnames.ProbeMetricStatus); len(s) != 1 || s[0][metricnames.ProbeAttrHost] != "static.example.com" {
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

// 标准变量给的服务名、集群名不盖过探测自己的：查询按 ServiceName 与集群取，盖掉了页面就没有数据；
// 给的环境、服务的命名空间照用（与主控共用一份 OTEL_RESOURCE_ATTRIBUTES）
func TestOTLPEmitter_StandardEnvCannotBreakQueries(t *testing.T) {
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "service.namespace=atlhyper,deployment.environment.name=prod,k8s.cluster.name=other")
	t.Setenv("OTEL_SERVICE_NAME", "atlhyper-controller")
	exp := &captureExporter{}
	e, err := newOTLPEmitter(context.Background(), exp, "cluster-1", selfresource.Resolve(selfresource.Inputs{K8sNamespace: "atlhyper-qa", PodName: "agent-1"}))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Emit(context.Background(), []Result{{Host: "shop.example.com", Path: "/", At: time.Now(), StatusCode: 200, TotalMs: 1}}); err != nil {
		t.Fatal(err)
	}
	res := map[string]string{}
	for _, kv := range exp.got[0].Resource.Attributes() {
		res[string(kv.Key)] = kv.Value.Emit()
	}
	if res["service.name"] != metricnames.ProbeServiceName || res["k8s.cluster.name"] != "cluster-1" ||
		res["service.namespace"] != "atlhyper" || res["deployment.environment.name"] != "prod" {
		t.Errorf("资源属性：%v", res)
	}
}
