package appshape

import (
	"bytes"
	"compress/gzip"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	logs "go.opentelemetry.io/proto/otlp/logs/v1"
	metrics "go.opentelemetry.io/proto/otlp/metrics/v1"
	resource "go.opentelemetry.io/proto/otlp/resource/v1"
	trace "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"AtlHyper/atlhyper_agent_v2/service/machineintake/otlpbody"
	"AtlHyper/model_v3/machine"
)

var (
	now  = time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC)
	from = Sender{Name: "docker-01", ID: "m1"}
)

func text(key, value string) *common.KeyValue {
	return &common.KeyValue{Key: key, Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: value}}}
}

func values(attrs []*common.KeyValue) map[string]string {
	out := map[string]string{}
	for _, a := range attrs {
		out[a.Key] = a.Value.GetStringValue()
	}
	return out
}

// impostor 自称是集群里 shop 命名空间的 checkout，跑在某台节点的某个 Pod 里
func impostor() *resource.Resource {
	return &resource.Resource{Attributes: []*common.KeyValue{
		text("service.name", "checkout"), text("service.namespace", "shop"), text("service.version", "1.2"), text("deployment.environment.name", "prod"),
		text("k8s.namespace.name", "shop"), text("k8s.pod.name", "checkout-1"), text("k8s.deployment.name", "checkout"), text("k8s.node.name", "node-1"), text("k8s.cluster.name", "other"),
		text("host.name", "node-1"), text("host.id", "x"), text("net.host.name", "node-1"), text("container.id", "abc"), text("cluster.name", "other"),
		text("telemetry.sdk.language", "go"), text("process.command_line", "app --password=secret"), text("service.instance.id", "i-1"),
	}}
}

func span(id byte, start time.Time, took time.Duration, attrs ...*common.KeyValue) *trace.Span {
	return &trace.Span{TraceId: bytes.Repeat([]byte{id}, 16), SpanId: bytes.Repeat([]byte{id}, 8), Name: "GET /pay", Kind: trace.Span_SPAN_KIND_SERVER,
		StartTimeUnixNano: uint64(start.UnixNano()), EndTimeUnixNano: uint64(start.Add(took).UnixNano()), Attributes: attrs}
}

func traceBody(t *testing.T, r *resource.Resource, spans ...*trace.Span) []byte {
	t.Helper()
	return encode(t, &coltrace.ExportTraceServiceRequest{ResourceSpans: []*trace.ResourceSpans{{Resource: r, ScopeSpans: []*trace.ScopeSpans{{Spans: spans}}}}})
}

func encode(t *testing.T, m proto.Message) []byte {
	t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func readSpans(t *testing.T, b Batch, keep ...bool) []*trace.ResourceSpans {
	t.Helper()
	if keep == nil {
		keep = slices.Repeat([]bool{true}, len(b.Items()))
	}
	out, err := b.Encode(keep)
	if err != nil {
		t.Fatal(err)
	}
	var req coltrace.ExportTraceServiceRequest
	if err := proto.Unmarshal(out, &req); err != nil {
		t.Fatal(err)
	}
	return req.ResourceSpans
}

// 自称是集群里的哪个服务、哪个 Pod、哪台机器，一样都不认：命名空间是 K8s 里不可能有的，机器按令牌写
func TestTraces_CannotPoseAsTheCluster(t *testing.T) {
	b, err := Traces(traceBody(t, impostor(), span(1, now, time.Second, text("http.route", "/pay"), text("k8s.pod.name", "checkout-1"))), "", from, now)
	if err != nil {
		t.Fatal(err)
	}
	got := readSpans(t, b)
	want := map[string]string{"service.name": "checkout", "service.namespace": "_outside.shop", "service.version": "1.2", "deployment.environment.name": "prod",
		"telemetry.sdk.language": "go", "service.instance.id": "i-1", "host.name": "docker-01", "host.id": "m1"}
	attrs := values(got[0].Resource.Attributes)
	for key, value := range want {
		if attrs[key] != value {
			t.Errorf("%s = %q，要 %q", key, attrs[key], value)
		}
	}
	for key := range attrs {
		if _, ok := want[key]; !ok {
			t.Errorf("不该留着 %s", key)
		}
	}
	if a := values(got[0].ScopeSpans[0].Spans[0].Attributes); a["http.route"] != "/pay" || len(a) != 1 {
		t.Errorf("这一段上的属性：%v", a)
	}

	for _, declared := range [][]*common.KeyValue{nil, {text("k8s.namespace.name", "shop")}, {text("service.namespace", "")}} {
		b, _ := Traces(traceBody(t, &resource.Resource{Attributes: declared}, span(1, now, 0)), "", from, now)
		attrs := values(readSpans(t, b)[0].Resource.Attributes)
		if attrs["service.namespace"] != machine.OutsideNamespace || attrs["service.name"] != "unknown_service" {
			t.Errorf("什么都没说：%v", attrs)
		}
	}
}

// 写得不成样子的段不要，别的照收；太长太多的截掉
func TestTraces_Bounds(t *testing.T) {
	bad := map[string]*trace.Span{"结束在开始前面": span(1, now, -time.Second), "太早": span(1, now.Add(-8*24*time.Hour), 0), "时钟快得离谱": span(1, now.Add(time.Hour), 0),
		"结束得太晚": span(1, now, time.Hour), "编号不对": span(1, now, 0), "上一段的编号不对": span(1, now, 0)}
	bad["编号不对"].TraceId = []byte("x")
	bad["上一段的编号不对"].ParentSpanId = []byte("x")
	for name, s := range bad {
		b, err := Traces(traceBody(t, impostor(), s, span(2, now, 0)), "", from, now)
		if err != nil || len(b.Items()) != 1 {
			t.Errorf("%s：%v，留下 %d 条链路", name, err, len(b.Items()))
		}
	}

	long := span(3, now, 0, text(strings.Repeat("k", 1000), "v"), text("exception.stacktrace", strings.Repeat("字", maxValue)))
	long.Name, long.TraceState = strings.Repeat("n", 9999), strings.Repeat("s", 9999)
	long.Kind, long.Status = 42, &trace.Status{Code: 42, Message: strings.Repeat("m", 99999)}
	for i := range 999 {
		long.Attributes = append(long.Attributes, text("a"+strings.Repeat("x", i%7), "v"))
		long.Events = append(long.Events, &trace.Span_Event{Name: "e"})
		long.Links = append(long.Links, &trace.Span_Link{TraceId: bytes.Repeat([]byte{1}, 16), SpanId: bytes.Repeat([]byte{1}, 8)})
	}
	b, _ := Traces(traceBody(t, impostor(), long), "", from, now)
	got := readSpans(t, b)[0].ScopeSpans[0].Spans[0]
	if len(got.Name) > maxName || got.TraceState != "" || got.Kind != 0 || got.Status.Code != 0 || len(got.Status.Message) > maxValue ||
		len(got.Attributes) > maxAttributes || len(got.Events) > maxInside || len(got.Links) > maxInside || len(got.Attributes[0].Key) > maxWord || len(got.Attributes[1].Value.GetStringValue()) > maxValue {
		t.Errorf("没有截：名字 %d，状态 %d，属性 %d，里面 %d、%d", len(got.Name), len(got.Status.Message), len(got.Attributes), len(got.Events), len(got.Links))
	}
	for name, body := range map[string][]byte{"不是 OTLP": []byte("hello"), "不是压缩包": []byte("hello")} {
		encoding := map[string]string{"不是压缩包": "gzip"}[name]
		if _, err := Traces(body, encoding, from, now); !errors.Is(err, otlpbody.ErrUnreadable) {
			t.Errorf("%s：%v", name, err)
		}
	}
	var packed bytes.Buffer
	zw := gzip.NewWriter(&packed)
	_, _ = zw.Write(traceBody(t, impostor(), span(1, now, 0)))
	_ = zw.Close()
	if b, err := Traces(packed.Bytes(), "gzip", from, now); err != nil || len(b.Items()) != 1 {
		t.Errorf("压缩过的：%v", err)
	}
}

// 一段里有一个不合法的字，换掉它，不把整批丢掉
func TestTraces_BrokenText(t *testing.T) {
	broken := traceBody(t, impostor(), span(1, now, 0, text("note", "bad XX word")), span(2, now, 0))
	at := bytes.Index(broken, []byte("bad XX word"))
	broken[at+4], broken[at+5] = 0xff, 0xfe
	b, err := Traces(broken, "", from, now)
	if err != nil || len(b.Items()) != 2 {
		t.Fatalf("%v，留下 %d 条", err, len(b.Items()))
	}
	if note := values(readSpans(t, b)[0].ScopeSpans[0].Spans[0].Attributes)["note"]; note != "bad ?? word" {
		t.Errorf("%q", note)
	}
}

// 一条链路要么整条收、要么整条不收；哪一条收不下就只少那一条
func TestTraces_WholeTraceOrNone(t *testing.T) {
	b, _ := Traces(traceBody(t, impostor(), span(1, now, 0), span(2, now, 0), span(1, now.Add(time.Second), 0)), "", from, now)
	items := b.Items()
	if len(items) != 2 || items[0].Count != 2 || items[1].Count != 1 || !items[0].At.Equal(now) || items[0].Size <= items[1].Size {
		t.Fatalf("两条链路：%+v", items)
	}
	got := readSpans(t, b, false, true)
	if spans := got[0].ScopeSpans[0].Spans; len(spans) != 1 || spans[0].TraceId[0] != 2 {
		t.Errorf("留下的：%v", spans)
	}
	if got := readSpans(t, b, false, false); len(got) != 0 {
		t.Errorf("都没收下还送了空的：%v", got)
	}
}

func metricBody(t *testing.T, list ...*metrics.Metric) []byte {
	t.Helper()
	return encode(t, &colmetrics.ExportMetricsServiceRequest{ResourceMetrics: []*metrics.ResourceMetrics{{Resource: impostor(), ScopeMetrics: []*metrics.ScopeMetrics{{Metrics: list}}}}})
}

func gauge(name string, at time.Time, attrs ...*common.KeyValue) *metrics.Metric {
	return &metrics.Metric{Name: name, Data: &metrics.Metric_Gauge{Gauge: &metrics.Gauge{DataPoints: []*metrics.NumberDataPoint{{TimeUnixNano: uint64(at.UnixNano()), Attributes: attrs,
		Value: &metrics.NumberDataPoint_AsDouble{AsDouble: 1}}}}}}
}

// 只收应用该有的指标：自称入口、节点、集群的一个都进不来，资源与标签上的自称也去掉
func TestMetrics_OnlyWhatAppsHave(t *testing.T) {
	histogram := &metrics.Metric{Name: "http.server.request.duration", Data: &metrics.Metric_Histogram{Histogram: &metrics.Histogram{DataPoints: []*metrics.HistogramDataPoint{
		{TimeUnixNano: uint64(now.UnixNano()), Count: 3, Attributes: []*common.KeyValue{text("http.route", "/pay"), text("k8s.pod.name", "checkout-1"), text("url.full", strings.Repeat("u", 999))},
			Exemplars: []*metrics.Exemplar{{TimeUnixNano: 1}}},
		{TimeUnixNano: uint64(now.Add(time.Hour).UnixNano()), Count: 9},
	}}}}
	b, err := Metrics(metricBody(t, gauge("ingress_request_total", now), gauge("node_load1", now), gauge("k8s.pod.memory.working_set", now), gauge("up", now), gauge("atlhyper_script_exit_code", now),
		gauge("container.memory.usage.total", now), gauge("go.goroutine.count", now.Add(-8*24*time.Hour)), histogram), "", from, now)
	if err != nil {
		t.Fatal(err)
	}
	if items := b.Items(); len(items) != 1 || !items[0].At.Equal(now) || items[0].Count != 1 {
		t.Fatalf("留下的：%+v", items)
	}
	out, _ := b.Encode([]bool{true})
	var req colmetrics.ExportMetricsServiceRequest
	_ = proto.Unmarshal(out, &req)
	if ns := values(req.ResourceMetrics[0].Resource.Attributes)["service.namespace"]; ns != "_outside.shop" {
		t.Errorf("命名空间 %q", ns)
	}
	points := req.ResourceMetrics[0].ScopeMetrics[0].Metrics[0].GetHistogram().DataPoints
	if len(points) != 1 || points[0].Count != 3 || len(points[0].Exemplars) != 0 {
		t.Fatalf("数据点：%v", points)
	}
	if a := values(points[0].Attributes); a["http.route"] != "/pay" || len(a["url.full"]) != maxWord || len(a) != 2 {
		t.Errorf("标签：%v", a)
	}
}

// 应用的日志留着级别、正文与它在哪条链路里；自称的去掉
func TestLogs(t *testing.T) {
	record := &logs.LogRecord{TimeUnixNano: uint64(now.UnixNano()), SeverityText: "ERROR", SeverityNumber: 17, TraceId: bytes.Repeat([]byte{1}, 16), SpanId: bytes.Repeat([]byte{1}, 8),
		Body: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: strings.Repeat("x", 99999)}}, Attributes: []*common.KeyValue{text("order", "7"), text("k8s.pod.name", "p")}}
	noTime := &logs.LogRecord{Body: record.Body, TraceId: []byte("x")}
	body := encode(t, &collogs.ExportLogsServiceRequest{ResourceLogs: []*logs.ResourceLogs{{Resource: impostor(), ScopeLogs: []*logs.ScopeLogs{{LogRecords: []*logs.LogRecord{record, noTime,
		{TimeUnixNano: uint64(now.Add(time.Hour).UnixNano()), Body: record.Body}}}}}}})
	b, err := Logs(body, "", from, now)
	if err != nil || len(b.Items()) != 2 {
		t.Fatalf("%v，留下 %d 条", err, len(b.Items()))
	}
	out, _ := b.Encode([]bool{true, true})
	var req collogs.ExportLogsServiceRequest
	_ = proto.Unmarshal(out, &req)
	got := req.ResourceLogs[0].ScopeLogs[0].LogRecords
	if a := values(got[0].Attributes); a["order"] != "7" || len(a) != 1 {
		t.Errorf("属性：%v", a)
	}
	if got[0].SeverityText != "ERROR" || len(got[0].TraceId) != 16 || len(got[0].Body.GetStringValue()) != maxValue {
		t.Errorf("第一条：%v", got[0].SeverityText)
	}
	if got[1].TimeUnixNano != uint64(now.UnixNano()) || got[1].TraceId != nil {
		t.Errorf("没写时刻的按收到的算，编号不对的不要：%d %x", got[1].TimeUnixNano, got[1].TraceId)
	}
	if ns := values(req.ResourceLogs[0].Resource.Attributes)["service.namespace"]; ns != "_outside.shop" {
		t.Errorf("命名空间 %q", ns)
	}
}
