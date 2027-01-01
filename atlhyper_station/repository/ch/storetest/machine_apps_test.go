//go:build realstore

package storetest

import (
	"context"
	"encoding/hex"
	"fmt"
	"slices"
	"testing"
	"time"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	logs "go.opentelemetry.io/proto/otlp/logs/v1"
	otlpmetrics "go.opentelemetry.io/proto/otlp/metrics/v1"
	resource "go.opentelemetry.io/proto/otlp/resource/v1"
	trace "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	tracequery "AtlHyper/atlhyper_station/repository/ch/query/trace"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/agentproto"
	"AtlHyper/model/apm"
)

// 外面的机器上的应用：两台机器上各跑一份，自称就是集群里 shop 的那个 checkout（连 Pod、节点都写着它的）
const (
	appRequests = 7
	outsideNS   = "_outside." + namespace
)

var appMachines = []string{"docker-01", "docker-02"}

func protoAttrs(list map[string]string) (out []*common.KeyValue) {
	for key, value := range list {
		out = append(out, &common.KeyValue{Key: key, Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: value}}})
	}
	return out
}

func sendMachineApps(t *testing.T, now time.Time) {
	t.Helper()
	claims := &resource.Resource{Attributes: protoAttrs(map[string]string{"service.name": service, "service.namespace": namespace, "deployment.environment.name": environment,
		"k8s.namespace.name": namespace, "k8s.pod.name": podName, "k8s.deployment.name": service, "k8s.node.name": nodeName, "host.name": nodeName})}
	parentTrace, _ := hex.DecodeString(traceID)
	parentSpan, _ := hex.DecodeString(fmt.Sprintf("%016x", 102)) // 集群里那一条链路上，checkout 调出去的那一段
	for m, name := range appMachines {
		spans := []*trace.Span{}
		for i := range appRequests {
			id := []byte(fmt.Sprintf("outside-%d-%06d", m, i))
			start := uint64(now.Add(-time.Duration(i) * time.Second).UnixNano())
			s := &trace.Span{TraceId: id[:16], SpanId: id[8:16], Name: "GET /balance", Kind: trace.Span_SPAN_KIND_SERVER, StartTimeUnixNano: start, EndTimeUnixNano: start + 5e6,
				Attributes: protoAttrs(map[string]string{"http.route": "/balance", "http.request.method": "GET"})}
			if m == 0 && i == 0 {
				s.TraceId, s.ParentSpanId = parentTrace, parentSpan
			}
			spans = append(spans, s)
		}
		at := uint64(now.UnixNano())
		number := func(metric string) *otlpmetrics.Metric {
			return &otlpmetrics.Metric{Name: metric, Data: &otlpmetrics.Metric_Sum{Sum: &otlpmetrics.Sum{AggregationTemporality: 2, DataPoints: []*otlpmetrics.NumberDataPoint{
				{TimeUnixNano: at, Attributes: protoAttrs(map[string]string{"service": "shop/checkout", "status_class": "5"}), Value: &otlpmetrics.NumberDataPoint_AsDouble{AsDouble: 7e6}}}}}}
		}
		for signal, body := range map[string]proto.Message{
			agentproto.SignalAppTraces: &coltrace.ExportTraceServiceRequest{ResourceSpans: []*trace.ResourceSpans{{Resource: claims, ScopeSpans: []*trace.ScopeSpans{{Spans: spans}}}}},
			agentproto.SignalAppMetrics: &colmetrics.ExportMetricsServiceRequest{ResourceMetrics: []*otlpmetrics.ResourceMetrics{{Resource: claims,
				ScopeMetrics: []*otlpmetrics.ScopeMetrics{{Metrics: []*otlpmetrics.Metric{number("go.goroutine.count"), number("ingress_request_total"), number("node_load1")}}}}}},
			agentproto.SignalAppLogs: &collogs.ExportLogsServiceRequest{ResourceLogs: []*logs.ResourceLogs{{Resource: claims, ScopeLogs: []*logs.ScopeLogs{{LogRecords: []*logs.LogRecord{
				{TimeUnixNano: at, SeverityText: "ERROR", SeverityNumber: 17, Body: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: "outside ledger failed"}}}}}}}}},
		} {
			raw, err := proto.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			handOver(t, agentproto.MachineBatch{ID: signal, MachineID: name, MachineName: name, Signal: signal, ContentType: "application/x-protobuf", Body: raw})
		}
	}
}

// 与集群里同名的那个永远是两个：各数各的，写着在哪几台机器上；一条链路跨着两边的连得上
func checkMachineApps(t *testing.T, client sdk.ClickHouseClient) {
	ctx := context.Background()
	traces := tracequery.NewTraceQueryRepository(client)
	services, err := traces.ListServices(ctx, time.Hour, "", "")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]apm.APMService{}
	for _, s := range services {
		if s.Name == service {
			seen[s.Namespace] = s
		}
	}
	in, out := seen[namespace], seen[outsideNS]
	if in.SpanCount != 40 || len(in.Machines) != 0 || in.K8sNamespace != namespace {
		t.Errorf("集群里的 %+v", in)
	}
	if out.SpanCount != int64(appRequests*len(appMachines)) || !slices.Equal(out.Machines, appMachines) || out.K8sNamespace != "" || out.Pod != "" || out.WorkloadName != "" || out.Environment != environment {
		t.Errorf("外面的 %+v", out)
	}
	topology, err := traces.GetTopology(ctx, time.Hour, "", "")
	if err != nil {
		t.Fatal(err)
	}
	from, to := apm.ServiceNodeID(namespace, service, environment), apm.ServiceNodeID(outsideNS, service, environment)
	if !slices.ContainsFunc(topology.Edges, func(e apm.TopologyEdge) bool { return e.Source == from && e.Target == to && e.CallCount == 1 }) {
		t.Errorf("依赖图上没有从 %s 到 %s 的一条", from, to)
	}
	for what, sql := range map[string]string{
		"夹带的入口请求数":     `SELECT count() FROM otel_metrics_sum WHERE Value = 7000000 AND MetricName != 'go.goroutine.count'`,
		"还带着自称的 k8s.*": `SELECT count() FROM otel_traces WHERE startsWith(ResourceAttributes['service.namespace'], '_outside') AND arrayExists(k -> startsWith(k, 'k8s.') AND k != 'k8s.cluster.name', mapKeys(ResourceAttributes))`,
		"机器写错了":        `SELECT count() FROM otel_logs WHERE Body = 'outside ledger failed' AND (ResourceAttributes['service.namespace'] != '` + outsideNS + `' OR NOT startsWith(ResourceAttributes['host.name'], 'docker-0'))`,
	} {
		var n uint64
		if err := client.QueryRow(ctx, sql).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s：%d 行 %v", what, n, err)
		}
	}
	var n uint64
	if err := client.QueryRow(ctx, `SELECT (SELECT count() FROM otel_logs WHERE Body = 'outside ledger failed') + (SELECT count() FROM otel_metrics_sum WHERE Value = 7000000)`).Scan(&n); err != nil || n != 4 {
		t.Errorf("日志与指标该各有两行：%d %v", n, err)
	}
}
