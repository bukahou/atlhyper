package podintake

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
	"go.opentelemetry.io/collector/receiver/receivertest"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"AtlHyper/atlhyper_agent/embedded/intakelimit"
	"AtlHyper/atlhyper_agent/samenode"
	"AtlHyper/common/collectorconfig"
)

// everyone 来的都当成从这一处来的
type everyone samenode.Where

func (e everyone) Find(netip.Addr) (samenode.Where, error) {
	if e == everyone(samenode.Elsewhere) {
		return samenode.Elsewhere, errors.New("从 eth0 出去，不是通进容器的")
	}
	return samenode.Where(e), nil
}

type host struct {
	component.Host
	extensions map[component.ID]component.Component
}

func (h host) GetExtensions() map[component.ID]component.Component { return h.extensions }

// running 跑起来的一个，与它后面收到的
type running struct {
	*Config
	component.Component
	traces  *consumertest.TracesSink
	metrics *consumertest.MetricsSink
	logs    *consumertest.LogsSink
	fails   atomic.Pointer[error] // 后面收不收
	limit   extension.Extension
}

func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

func start(t *testing.T, from samenode.Where) *running {
	t.Helper()
	limits := intakelimit.NewFactory()
	id := component.NewID(limits.Type())
	limit, err := limits.Create(t.Context(), extension.Settings{ID: id, TelemetrySettings: componenttest.NewNopTelemetrySettings()}, &intakelimit.Config{MaxRequests: 1})
	if err != nil {
		t.Fatal(err)
	}
	factory := newFactory(everyone(from))
	r := &running{Config: factory.CreateDefaultConfig().(*Config), traces: new(consumertest.TracesSink), metrics: new(consumertest.MetricsSink), logs: new(consumertest.LogsSink), limit: limit}
	r.GRPC, r.HTTP, r.Limit = freeAddress(t), freeAddress(t), id
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	set := receivertest.NewNopSettings(factory.Type())
	accept := func() error {
		if err := r.fails.Load(); err != nil {
			return *err
		}
		return nil
	}
	traces, err := factory.CreateTraces(t.Context(), set, r.Config, tracesTo{r.traces, accept})
	if err != nil {
		t.Fatal(err)
	}
	metrics, err := factory.CreateMetrics(t.Context(), set, r.Config, r.metrics)
	if err != nil {
		t.Fatal(err)
	}
	logs, err := factory.CreateLogs(t.Context(), set, r.Config, r.logs)
	if err != nil {
		t.Fatal(err)
	}
	r.Component = traces
	h := host{componenttest.NewNopHost(), map[component.ID]component.Component{id: limit}}
	for _, c := range []component.Component{traces, metrics, logs} { // 采集器对每种信号各起停一次
		if err := c.Start(t.Context(), h); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := c.Shutdown(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	return r
}

type tracesTo struct {
	*consumertest.TracesSink
	accept func() error
}

func (s tracesTo) ConsumeTraces(ctx context.Context, td ptrace.Traces) error {
	if err := s.accept(); err != nil {
		return err
	}
	return s.TracesSink.ConsumeTraces(ctx, td)
}

// 应用自己写了 Pod 的地址，还写了我们自己用的那一项
var claims = map[string]any{"service.name": "checkout", "k8s.pod.ip": "10.9.9.9", collectorconfig.SenderPodIP: "10.8.8.8", collectorconfig.SenderPrefix + "x": "y"}

func someTraces(t *testing.T) ptrace.Traces {
	t.Helper()
	td := ptrace.NewTraces()
	for range 2 {
		r := td.ResourceSpans().AppendEmpty()
		if err := r.Resource().Attributes().FromRaw(claims); err != nil {
			t.Fatal(err)
		}
		r.ScopeSpans().AppendEmpty().Spans().AppendEmpty().SetName("GET /cart")
	}
	return td
}

func (r *running) post(t *testing.T, path string, body []byte) *http.Response {
	t.Helper()
	resp, err := http.Post("http://"+r.HTTP+path, "application/x-protobuf", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp
}

func (r *running) dial(t *testing.T) *grpc.ClientConn {
	t.Helper()
	conn, err := grpc.NewClient(r.GRPC, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// 两种协议、三种信号都收；每份资源上写着连过来的那个 Pod，应用自己说的原样留着，冒用我们自己那几项的去掉
func TestIntake_StampsTheSender(t *testing.T) {
	for where, wantIP := range map[samenode.Where]string{samenode.APod: "127.0.0.1", samenode.TheMachine: ""} {
		r := start(t, where)
		conn := r.dial(t)
		request := ptraceotlp.NewExportRequestFromTraces(someTraces(t))
		if _, err := ptraceotlp.NewGRPCClient(conn).Export(t.Context(), request); err != nil {
			t.Fatal(err)
		}
		body, err := request.MarshalProto()
		if err != nil {
			t.Fatal(err)
		}
		if resp := r.post(t, "/v1/traces", body); resp.StatusCode != http.StatusOK {
			t.Fatal(resp.Status)
		}
		ld, md := plog.NewLogs(), pmetric.NewMetrics()
		record := ld.ResourceLogs().AppendEmpty()
		record.ScopeLogs().AppendEmpty().LogRecords().AppendEmpty().Body().SetStr("hello")
		point := md.ResourceMetrics().AppendEmpty()
		point.ScopeMetrics().AppendEmpty().Metrics().AppendEmpty().SetEmptyGauge().DataPoints().AppendEmpty()
		_ = record.Resource().Attributes().FromRaw(claims)
		_ = point.Resource().Attributes().FromRaw(claims)
		if _, err := plogotlp.NewGRPCClient(conn).Export(t.Context(), plogotlp.NewExportRequestFromLogs(ld)); err != nil {
			t.Fatal(err)
		}
		if _, err := pmetricotlp.NewGRPCClient(conn).Export(t.Context(), pmetricotlp.NewExportRequestFromMetrics(md)); err != nil {
			t.Fatal(err)
		}

		var got []map[string]any
		for _, td := range r.traces.AllTraces() {
			for _, rs := range td.ResourceSpans().All() {
				got = append(got, rs.Resource().Attributes().AsRaw())
			}
		}
		for _, ld := range r.logs.AllLogs() {
			got = append(got, ld.ResourceLogs().At(0).Resource().Attributes().AsRaw())
		}
		for _, md := range r.metrics.AllMetrics() {
			got = append(got, md.ResourceMetrics().At(0).Resource().Attributes().AsRaw())
		}
		if len(got) != 6 {
			t.Fatalf("收到 %d 份资源，要 6 份", len(got))
		}
		for _, attributes := range got {
			ip, _ := attributes[collectorconfig.SenderPodIP].(string)
			before, _ := attributes[collectorconfig.SenderCreatedBefore].(string)
			if ip != wantIP || (before != "") != (wantIP != "") || attributes["k8s.pod.ip"] != "10.9.9.9" || attributes[collectorconfig.SenderPrefix+"x"] != nil {
				t.Errorf("从 %d 来的：%v", where, attributes)
			}
			if at, err := time.Parse(time.RFC3339, before); before != "" && (err != nil || time.Until(at) < collectorconfig.SenderClockSlack-3*time.Second || time.Until(at) > collectorconfig.SenderClockSlack) {
				t.Errorf("在什么之前 %q", before)
			}
		}
	}
}

// 别处来的刚连上就断开：什么都不用送，一个字节也收不到
func TestIntake_RefusesOtherMachines(t *testing.T) {
	r := start(t, samenode.Elsewhere)
	for _, address := range []string{r.GRPC, r.HTTP} {
		for range 3 {
			conn, err := net.Dial("tcp", address)
			if err != nil {
				t.Fatal(err)
			}
			_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
			n, err := conn.Read(make([]byte, 1))
			var timeout net.Error
			if n != 0 || err == nil || errors.As(err, &timeout) && timeout.Timeout() {
				t.Errorf("%s：读到 %d 个字节，%v", address, n, err)
			}
			_ = conn.Close()
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if _, err := ptraceotlp.NewGRPCClient(r.dial(t)).Export(ctx, ptraceotlp.NewExportRequestFromTraces(someTraces(t))); err == nil {
		t.Error("gRPC 送进来了")
	}
	if n := r.traces.SpanCount(); n != 0 {
		t.Errorf("收到了 %d 条", n)
	}
}

// 后面收不了时明确说没有收下，而且说得出可以再送；同时收几个的那道限制在两个口上都管用
func TestIntake_SaysWhenItDidNotTakeIt(t *testing.T) {
	r := start(t, samenode.APod)
	client := ptraceotlp.NewGRPCClient(r.dial(t))
	request := ptraceotlp.NewExportRequestFromTraces(someTraces(t))
	body, err := request.MarshalProto()
	if err != nil {
		t.Fatal(err)
	}
	full := errors.New("满了")
	r.fails.Store(&full)
	if _, err := client.Export(t.Context(), request); status.Code(err) != codes.Unavailable {
		t.Errorf("gRPC 回 %v", err)
	}
	if resp := r.post(t, "/v1/traces", body); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("HTTP 回 %s", resp.Status)
	}
	r.fails.Store(nil)

	// 一个占着不走（正文送到一半）：别的不收
	slow, err := net.Dial("tcp", r.HTTP)
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Close()
	if _, err := io.WriteString(slow, "POST /v1/traces HTTP/1.1\r\nHost: x\r\nContent-Type: application/x-protobuf\r\nContent-Length: 100\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, err := client.Export(t.Context(), request)
		if status.Code(err) == codes.Unavailable {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("占着的时候 gRPC 回 %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if resp := r.post(t, "/v1/traces", body); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("占着的时候 HTTP 回 %s", resp.Status)
	}
}

// 官方的接收器自己开的那个口没有人用，连上了也送不进来
func TestIntake_TheUnusedSocketTakesNothing(t *testing.T) {
	r := start(t, samenode.APod)
	client := http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "unix", r.shared.official.Protocols.HTTP.Get().ServerConfig.NetAddr.Endpoint)
	}}}
	body, err := ptraceotlp.NewExportRequestFromTraces(someTraces(t)).MarshalProto()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Post("http://unused/v1/traces", "application/x-protobuf", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden || r.traces.SpanCount() != 0 {
		t.Errorf("回 %s，收到 %d 条", resp.Status, r.traces.SpanCount())
	}
}

// 口被占着时起不来，说得出是哪一个，已经开了的那个也关掉
func TestIntake_PortTaken(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	factory := newFactory(everyone(samenode.APod))
	cfg := factory.CreateDefaultConfig().(*Config)
	limits := intakelimit.NewFactory()
	id := component.NewID(limits.Type())
	limit, _ := limits.Create(t.Context(), extension.Settings{ID: id, TelemetrySettings: componenttest.NewNopTelemetrySettings()}, &intakelimit.Config{MaxRequests: 1})
	cfg.GRPC, cfg.HTTP, cfg.Limit = freeAddress(t), taken.Addr().String(), id
	r, err := factory.CreateTraces(t.Context(), receivertest.NewNopSettings(factory.Type()), cfg, new(consumertest.TracesSink))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(t.Context(), host{componenttest.NewNopHost(), map[component.ID]component.Component{id: limit}}); err == nil || !bytes.Contains([]byte(err.Error()), []byte(cfg.HTTP)) {
		t.Errorf("起来时 %v", err)
	}
	if conn, err := net.Dial("tcp", cfg.GRPC); err == nil {
		_ = conn.Close()
		t.Error("gRPC 的口还开着")
	}
}

func TestConfig(t *testing.T) {
	limit := component.MustNewID("intake_limit")
	for name, c := range map[string]Config{"没有主机": {GRPC: ":4317", HTTP: "192.0.2.10:4318", Limit: limit}, "没写 http": {GRPC: "192.0.2.10:4317", Limit: limit}, "没写限量": {GRPC: "192.0.2.10:4317", HTTP: "192.0.2.10:4318"}} {
		if c.Validate() == nil {
			t.Errorf("%s：没有查出来", name)
		}
	}
}
