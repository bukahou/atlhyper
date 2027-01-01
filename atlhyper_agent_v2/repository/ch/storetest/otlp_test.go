//go:build realstore

package storetest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/service/probe"
	"AtlHyper/common/metricnames"
	"AtlHyper/common/selfresource"
	"AtlHyper/model_v3/apm"
	probemodel "AtlHyper/model_v3/probe"
)

type object = map[string]any

// attributes 属性写成 OTLP 的 JSON
func attributes(values map[string]any) []object {
	out := []object{}
	for key, value := range values {
		var v object
		switch x := value.(type) {
		case int:
			v = object{"intValue": strconv.Itoa(x)}
		case float64:
			v = object{"doubleValue": x}
		case []string:
			list := []object{}
			for _, s := range x {
				list = append(list, object{"stringValue": s})
			}
			v = object{"arrayValue": object{"values": list}}
		default:
			v = object{"stringValue": fmt.Sprint(x)}
		}
		out = append(out, object{"key": key, "value": v})
	}
	return out
}

func nanos(t time.Time) string { return strconv.FormatInt(t.UnixNano(), 10) }

// send 发给 Station 的采集器，与应用走同一个口
func send(t testing.TB, signal string, body object) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Post(stationURL+"/v1/"+signal, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || bytes.Contains(answer, []byte("rejected")) {
		t.Fatalf("%s 没有收下：%s %s", signal, resp.Status, answer)
	}
}

// resourceOf 一个服务自己报的，与它落在哪个 Pod
func resourceOf(name string) map[string]any {
	return map[string]any{"service.name": name, "service.namespace": namespace, "service.version": "1.2.3", "service.instance.id": name + "-1",
		"deployment.environment.name": environment, "telemetry.sdk.language": "go", "telemetry.sdk.name": "opentelemetry", "telemetry.sdk.version": "1.0.0",
		"k8s.namespace.name": namespace, "k8s.pod.name": podName, "k8s.pod.uid": "00000000-0000-0000-0000-0000000000c0", "k8s.node.name": nodeName, "k8s.deployment.name": name}
}

type span struct {
	trace, id, parent, name string
	kind                    int // 2 服务端 · 3 客户端 · 1 内部
	start                   time.Time
	took                    time.Duration
	failed                  bool
	state                   string
	attrs                   map[string]any
	exception               string
}

func (s span) object() object {
	out := object{"traceId": s.trace, "spanId": s.id, "name": s.name, "kind": s.kind, "startTimeUnixNano": nanos(s.start), "endTimeUnixNano": nanos(s.start.Add(s.took)),
		"attributes": attributes(s.attrs), "status": object{}}
	if s.parent != "" {
		out["parentSpanId"] = s.parent
	}
	if s.state != "" {
		out["traceState"] = s.state
	}
	if s.failed {
		out["status"] = object{"code": 2, "message": "payment refused"}
	}
	if s.exception != "" {
		out["events"] = []object{{"name": "exception", "timeUnixNano": nanos(s.start.Add(s.took)), "attributes": attributes(map[string]any{
			"exception.type": s.exception, "exception.message": "card refused", "exception.stacktrace": "at pay\nat order"})}}
	}
	return out
}

func spansOf(name string, spans ...span) object {
	list := []object{}
	for _, s := range spans {
		list = append(list, s.object())
	}
	return object{"resource": object{"attributes": attributes(resourceOf(name))}, "scopeSpans": []object{{"scope": object{"name": "storetest"}, "spans": list}}}
}

// sendTraces 下单（经 checkout 调 payment 与数据库，有成功有失败有慢的）、只送来一成的、调大模型的
func sendTraces(t testing.TB, now time.Time) {
	t.Helper()
	for i := range 40 {
		start := now.Add(-time.Duration(i*20) * time.Second)
		trace, failed := fmt.Sprintf("%032x", i+1), i%4 == 0
		if i == 0 {
			trace = traceID
		}
		took, code := time.Duration(20+i*5)*time.Millisecond, 200
		var failure string
		if failed {
			code, failure = 503, "PaymentError"
		}
		id := func(n int) string { return fmt.Sprintf("%016x", (i+1)*100+n) }
		checkout := []span{
			{trace: trace, id: id(1), name: "POST /orders", kind: 2, start: start, took: took, failed: failed, exception: failure, attrs: map[string]any{
				"http.request.method": "POST", "http.route": "/orders", "url.path": "/orders", "http.response.status_code": code, "server.address": probedHost,
				"client.address": "203.0.113.7", "user_agent.original": "curl/8.0"}},
			{trace: trace, id: id(2), parent: id(1), name: "POST", kind: 3, start: start.Add(time.Millisecond), took: took / 2, failed: failed, attrs: map[string]any{
				"http.request.method": "POST", "http.response.status_code": code, "server.address": "payment.shop.svc.cluster.local", "server.port": 8080, "url.full": "http://payment.shop.svc.cluster.local:8080/pay"}},
			{trace: trace, id: id(3), parent: id(1), name: "INSERT orders", kind: 3, start: start.Add(took / 2), took: took / 4, attrs: map[string]any{
				"db.system.name": "mysql", "db.namespace": "shop", "db.collection.name": "orders", "db.operation.name": "INSERT", "db.query.text": "INSERT INTO orders VALUES (?)",
				"server.address": "mysql.shop.svc.cluster.local", "server.port": 3306}},
		}
		payment := span{trace: trace, id: id(4), parent: id(2), name: "POST /pay", kind: 2, start: start.Add(2 * time.Millisecond), took: took / 3, failed: failed,
			attrs: map[string]any{"http.request.method": "POST", "http.route": "/pay", "http.response.status_code": code}}
		// 只送来一成的：比例写在 tracestate 里
		sampled := span{trace: fmt.Sprintf("%032x", 5000+i), id: fmt.Sprintf("%016x", 5000+i), name: "GET /items", kind: 2, start: start, took: 8 * time.Millisecond, state: sampledTenth,
			attrs: map[string]any{"http.request.method": "GET", "http.route": "/items", "http.response.status_code": 200}}
		send(t, "traces", object{"resourceSpans": []object{spansOf(service, checkout...), spansOf("payment", payment), spansOf("catalog", sampled)}})
	}
	agent := span{trace: genAITraceID, id: "00f067aa0ba902b7", name: "invoke_agent helper", kind: 1, start: now.Add(-time.Minute), took: 3 * time.Second,
		attrs: map[string]any{"gen_ai.operation.name": "invoke_agent", "gen_ai.agent.name": "helper", "gen_ai.conversation.id": "conversation-1"}}
	chat := span{trace: genAITraceID, id: "00f067aa0ba902b8", parent: agent.id, name: "chat example-model", kind: 3, start: agent.start.Add(100 * time.Millisecond), took: 2 * time.Second,
		attrs: map[string]any{"gen_ai.operation.name": "chat", "gen_ai.provider.name": "example", "gen_ai.request.model": "example-model", "gen_ai.response.model": "example-model-1", "gen_ai.usage.input_tokens": 1200,
			"gen_ai.usage.output_tokens": 300, "gen_ai.response.finish_reasons": []string{"stop"}, "gen_ai.input.messages": `[{"role":"user"}]`, "gen_ai.output.messages": `[{"role":"assistant"}]`}}
	tool := span{trace: genAITraceID, id: "00f067aa0ba902b9", parent: agent.id, name: "execute_tool search", kind: 1, start: agent.start.Add(2200 * time.Millisecond), took: 100 * time.Millisecond,
		attrs: map[string]any{"gen_ai.operation.name": "execute_tool", "gen_ai.tool.name": "search", "gen_ai.tool.call.id": "call-1", "gen_ai.tool.type": "function"}}
	send(t, "traces", object{"resourceSpans": []object{spansOf("assistant", agent, chat, tool)}})
}

// sampledTenth 每 10 条送来 1 条（OpenTelemetry 的写法：门槛是丢掉的那一份）
const sampledTenth = "ot=th:e6666666666666"

func sendLogs(t testing.TB, now time.Time) {
	t.Helper()
	records := func(n int, severity string, number int, body, trace string) []object {
		out := []object{}
		for i := range n {
			at := nanos(now.Add(-time.Duration(i*10) * time.Second))
			r := object{"timeUnixNano": at, "observedTimeUnixNano": at, "severityText": severity, "severityNumber": number, "body": object{"stringValue": fmt.Sprintf("%s %d", body, i)}}
			if trace != "" {
				r["traceId"], r["spanId"] = trace, fmt.Sprintf("%016x", 101)
				r["attributes"] = attributes(map[string]any{"exception.type": "PaymentError", "exception.message": "card refused"})
			}
			out = append(out, r)
		}
		return out
	}
	app := object{"resource": object{"attributes": attributes(resourceOf(service))}, "scopeLogs": []object{{"scope": object{"name": "orders"},
		"logRecords": append(records(30, "INFO", 9, "order placed", ""), records(12, "ERROR", 17, "payment failed", traceID)...)}}}
	// 从容器的输出收来的：没有服务名
	fromContainer := object{"resource": object{"attributes": attributes(map[string]any{"k8s.namespace.name": "database", "k8s.pod.name": "mysql-0", "k8s.container.name": "mysql", "k8s.statefulset.name": "mysql"})},
		"scopeLogs": []object{{"scope": object{}, "logRecords": records(25, "WARN", 13, "slow query", "")}}}
	send(t, "logs", object{"resourceLogs": []object{app, fromContainer}})
}

// processStart 累计的数从什么时候开始数的：同一个进程只有一个
var processStart = time.Now().Add(-time.Hour)

// 三种指标各一个数据点
func gauge(name string, value float64, at time.Time, attrs map[string]any) object {
	return object{"name": name, "gauge": object{"dataPoints": []object{{"timeUnixNano": nanos(at), "asDouble": value, "attributes": attributes(attrs)}}}}
}

func sum(name string, value float64, at time.Time, attrs map[string]any) object {
	return object{"name": name, "sum": object{"aggregationTemporality": 2, "isMonotonic": true,
		"dataPoints": []object{{"startTimeUnixNano": nanos(processStart), "timeUnixNano": nanos(at), "asDouble": value, "attributes": attributes(attrs)}}}}
}

func histogram(name string, count int, at time.Time, attrs map[string]any) object {
	return object{"name": name, "histogram": object{"aggregationTemporality": 2, "dataPoints": []object{{"startTimeUnixNano": nanos(processStart), "timeUnixNano": nanos(at),
		"count": strconv.Itoa(count), "sum": float64(count) * 0.02, "bucketCounts": []string{"0", strconv.Itoa(count), "0"}, "explicitBounds": []float64{0.01, 0.05}, "attributes": attributes(attrs)}}}}
}

func metricsOf(resource map[string]any, list []object) object {
	return object{"resource": object{"attributes": attributes(resource)}, "scopeMetrics": []object{{"scope": object{"name": "storetest"}, "metrics": list}}}
}

// sendMetrics 服务的运行时与自己数的请求、kubelet 的用量。名字都从查询那一侧的清单里取
func sendMetrics(t testing.TB, now time.Time) {
	t.Helper()
	for i := range 10 {
		at, step := now.Add(-time.Duration(10-i)*time.Minute), float64(i+1)
		var app []object
		for _, s := range apm.RuntimeSumSources {
			attrs := map[string]any{}
			if s.Attr != "" {
				attrs[s.Attr] = s.Value
			}
			if s.PoolAttr != "" {
				attrs[s.PoolAttr] = "main"
			}
			app = append(app, sum(s.Name, 10*step, at, attrs))
		}
		for _, s := range apm.RuntimeHistogramSources {
			attrs := map[string]any{}
			if s.PoolAttr != "" {
				attrs[s.PoolAttr] = "main"
			}
			app = append(app, histogram(s.Name, 5*(i+1), at, attrs))
		}
		for _, name := range apm.RequestDurationMetrics {
			app = append(app, histogram(name, 100*(i+1), at, map[string]any{"http.request.method": "POST", "http.route": "/orders", "http.response.status_code": 200}))
		}
		pod := map[string]any{metricnames.KubeletAttrNamespace: namespace, metricnames.KubeletAttrPod: podName, "k8s.pod.uid": "00000000-0000-0000-0000-0000000000c0"}
		inContainer := map[string]any{metricnames.KubeletAttrNamespace: namespace, metricnames.KubeletAttrPod: podName, metricnames.KubeletAttrContainer: container}
		run := map[string]any{metricnames.KubeletAttrContainerID: "run-1"}
		send(t, "metrics", object{"resourceMetrics": []object{
			metricsOf(resourceOf(service), app),
			metricsOf(pod, []object{gauge(metricnames.KubeletPodCPU, 0.1*step, at, nil), gauge(metricnames.KubeletPodMemory, 1e8*step, at, nil)}),
			metricsOf(inContainer, []object{gauge(metricnames.KubeletContainerCPU, 0.1*step, at, nil), gauge(metricnames.KubeletContainerMemory, 1e8*step, at, nil),
				sum(metricnames.KubeletThrottlePeriods, 100*step, at, run), sum(metricnames.KubeletThrottledPeriods, 10*step, at, run), sum(metricnames.KubeletThrottledTime, 1e9*step, at, run)}),
			metricsOf(map[string]any{metricnames.KubeletAttrNamespace: namespace, metricnames.KubeletAttrPVC: claim}, []object{gauge(metricnames.KubeletVolumeCapacity, 1e10, at, nil), gauge(metricnames.KubeletVolumeAvailable, 1e10-1e8*step, at, nil)}),
		}})
	}
}

// sendProbes 外部探测由 Station 自己的发出端发
func sendProbes(t testing.TB, now time.Time) {
	t.Helper()
	ctx := context.Background()
	emitter, err := probe.NewOTLPEmitter(ctx, "http://127.0.0.1:4317", clusterName, selfresource.Identity{ServiceNamespace: "atlhyper", InstanceID: "station-1", K8sNamespace: "atlhyper", PodName: "station-1"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 4 {
		r := probe.Result{Host: probedHost, Scheme: probemodel.SchemeHTTPS, Path: "/", At: now, TotalMs: 30, StatusCode: 200, Server: "nginx", ContentType: "text/html",
			Phases: probemodel.Phases{DNS: 1, Connect: 2, TLS: 5, TTFB: 20}, CertNotAfter: now.Add(30 * 24 * time.Hour), Secured: true}
		if i == 2 {
			r.StatusCode, r.TotalMs = 502, 80
		}
		if err := emitter.Emit(ctx, []probe.Result{r}); err != nil {
			t.Fatal(err)
		}
	}
	if err := emitter.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}
