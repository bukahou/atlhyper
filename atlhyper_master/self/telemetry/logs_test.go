package telemetry

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"strings"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/trace"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/common/logger"
)

// memoryLogExporter 记下发出去的日志（采集器的替身）
type memoryLogExporter struct {
	mu      sync.Mutex
	records []sdklog.Record
	fail    error
}

func (e *memoryLogExporter) Export(_ context.Context, records []sdklog.Record) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.fail != nil {
		return e.fail
	}
	for _, r := range records {
		e.records = append(e.records, r.Clone())
	}
	return nil
}
func (e *memoryLogExporter) Shutdown(context.Context) error   { return nil }
func (e *memoryLogExporter) ForceFlush(context.Context) error { return nil }

func (e *memoryLogExporter) all() []sdklog.Record {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]sdklog.Record(nil), e.records...)
}

func logAttrs(r sdklog.Record) map[string]string {
	out := map[string]string{}
	r.WalkAttributes(func(kv attribute.KeyValue) bool {
		out[string(kv.Key)] = kv.Value.Emit()
		return true
	})
	return out
}

// installForTest 装上内存里的出口（同步处理），stdout 写进 buf；用完摘掉
func installForTest(t *testing.T) (*memoryLogExporter, *bytes.Buffer, *Provider) {
	t.Helper()
	var buf bytes.Buffer
	logger.Init(logger.Config{Level: "info", Format: "text", Output: &buf})
	res, err := newResource(context.Background(), config.TelemetryConfig{ServiceName: "atlhyper-controller", PodNamespace: "atlhyper-qa", PodName: "atlhyper-controller-abc"})
	if err != nil {
		t.Fatal(err)
	}
	exp := &memoryLogExporter{}
	p := &Provider{}
	installLogs(p, sdklog.NewSimpleProcessor(exp), res)
	t.Cleanup(func() {
		_ = p.Shutdown(context.Background())
		logger.Init(logger.Config{})
	})
	return exp, &buf, p
}

func spanContext(t *testing.T) (context.Context, trace.SpanContext) {
	t.Helper()
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10},
		SpanID:     trace.SpanID{0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18},
		TraceFlags: trace.FlagsSampled,
	})
	return trace.ContextWithSpanContext(context.Background(), sc), sc
}

// 带 ctx 写的日志（ctx 里有段）发出去时带 trace / span id，资源属性与链路同一份；没有段的不带
func TestLogExport_TraceContextAndResource(t *testing.T) {
	exp, _, _ := installForTest(t)
	ctx, sc := spanContext(t)
	mod := logger.Module("Gateway")
	mod.InfoContext(ctx, "HTTP 请求", "method", "POST", "status", 201)
	mod.Info("没有段")

	got := exp.all()
	if len(got) != 2 {
		t.Fatalf("应发出 2 条，实际 %d", len(got))
	}
	if got[0].TraceID() != sc.TraceID() || got[0].SpanID() != sc.SpanID() {
		t.Errorf("带段的日志应带 trace / span id：%v %v", got[0].TraceID(), got[0].SpanID())
	}
	if got[1].TraceID().IsValid() || got[1].SpanID().IsValid() {
		t.Error("没有段的日志不带 trace id")
	}
	res := map[string]string{}
	for _, kv := range got[0].Resource().Attributes() {
		res[string(kv.Key)] = kv.Value.Emit()
	}
	if res[string(semconv.ServiceNameKey)] != "atlhyper-controller" || res[string(semconv.ServiceNamespaceKey)] != "atlhyper-qa" ||
		res[string(semconv.DeploymentEnvironmentNameKey)] != "qa" || res[string(semconv.K8SPodNameKey)] != "atlhyper-controller-abc" {
		t.Errorf("资源属性应与链路同一份：%v", res)
	}
	attrs := logAttrs(got[0])
	if attrs["module"] != "Gateway" || attrs["method"] != "POST" || attrs["status"] != "201" {
		t.Errorf("属性照带：%v", attrs)
	}
	if got[0].Body().AsString() != "HTTP 请求" || got[0].SeverityText() != "INFO" {
		t.Errorf("正文与级别：%q %q", got[0].Body().AsString(), got[0].SeverityText())
	}
}

// 带 error 类型的值时补 exception.type / exception.message；只看值的类型，不看句子里有没有「失败」「error」
func TestLogExport_ErrorCarriesException(t *testing.T) {
	exp, _, _ := installForTest(t)
	ctx, _ := spanContext(t)
	mod := logger.Module("AgentSDK")
	pathErr := &fs.PathError{Op: "open", Path: "/data/a.db", Err: fs.ErrNotExist}
	mod.ErrorContext(ctx, "处理器错误", "err", pathErr)
	mod.WarnContext(ctx, "处理快照失败 error timeout", "reason", "error: timeout")
	mod.WarnContext(ctx, "包了一层", "err", errors.Join(errors.New("first")))

	got := exp.all()
	if len(got) != 3 {
		t.Fatalf("应发出 3 条，实际 %d", len(got))
	}
	first := logAttrs(got[0])
	if first[string(semconv.ExceptionTypeKey)] != "*fs.PathError" || first[string(semconv.ExceptionMessageKey)] != pathErr.Error() {
		t.Errorf("带错误的应有 exception.*：%v", first)
	}
	second := logAttrs(got[1])
	if _, ok := second[string(semconv.ExceptionTypeKey)]; ok {
		t.Errorf("句子与字符串值里有「error」但没有错误值，不补 exception.*：%v", second)
	}
	if second["reason"] != "error: timeout" {
		t.Errorf("字符串值照带：%v", second)
	}
	if third := logAttrs(got[2]); third[string(semconv.ExceptionMessageKey)] != "first" || third[string(semconv.ExceptionTypeKey)] == "" {
		t.Errorf("任何 error 类型的值都补：%v", third)
	}
}

// 阳性对照：装了出口 stdout 照旧；摘掉之后照旧只写 stdout、不再发
func TestLogExport_StdoutKeptAndDetachOnShutdown(t *testing.T) {
	exp, buf, p := installForTest(t)
	logger.Module("Processor").Info("快照处理完成", "cluster", "cluster-a")
	if !strings.Contains(buf.String(), "msg=快照处理完成 module=Processor cluster=cluster-a") {
		t.Fatalf("stdout 照旧：%q", buf.String())
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if logger.Exporting() {
		t.Error("关闭时摘掉出口")
	}
	logger.Module("Master").Info("已停止")
	if !strings.Contains(buf.String(), "已停止") || len(exp.all()) != 1 {
		t.Errorf("关闭之后只写 stdout：发出 %d 条", len(exp.all()))
	}
}

// 采集器不在：写日志的一方不受影响（stdout 一条不少），关闭按时返回
func TestSetup_UnreachableEndpointLoggingUnaffected(t *testing.T) {
	var buf bytes.Buffer
	logger.Init(logger.Config{Level: "info", Format: "text", Output: &buf})
	t.Cleanup(func() { logger.Init(logger.Config{}) })
	p, err := Setup(context.Background(), config.TelemetryConfig{OTLPEndpoint: "http://127.0.0.1:1", ServiceName: "atlhyper-controller"})
	if err != nil {
		t.Fatal(err)
	}
	if !logger.Exporting() {
		t.Fatal("配了地址时装上日志出口")
	}
	ctx, _ := spanContext(t)
	const n = 5000 // 超过批处理队列（默认 2048），队列满了丢弃而不是挡住写日志的一方
	for i := range n {
		logger.Module("Gateway").InfoContext(ctx, "HTTP 请求", "i", i)
	}
	if got := strings.Count(buf.String(), "msg=\"HTTP 请求\""); got != n {
		t.Errorf("stdout 应一条不少：%d / %d", got, n)
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_ = p.Shutdown(shutdownCtx) // 发不出去是预期的，只要按时返回
	if logger.Exporting() {
		t.Error("关闭后摘掉出口")
	}
}

// 导出一直出错：第一次立刻记，之后 5 分钟内不再记，过了 5 分钟记一条并带上中间错了几次
func TestExportErrorReporter_Throttled(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var lines []map[string]any
	r := newExportErrorReporter(func() time.Time { return now }, func(msg string, args ...any) {
		rec := map[string]any{"msg": msg}
		for i := 0; i+1 < len(args); i += 2 {
			rec[args[i].(string)] = args[i+1]
		}
		lines = append(lines, rec)
	})
	boom := errors.New("connection refused")
	for range 100 {
		r.Handle(boom)
		now = now.Add(time.Second)
	}
	if len(lines) != 1 || lines[0]["err"] != boom || lines[0]["suppressedSinceLast"] != 0 {
		t.Fatalf("5 分钟内只记第一次：%v", lines)
	}
	now = now.Add(exportErrorEvery)
	r.Handle(boom)
	if len(lines) != 2 || lines[1]["suppressedSinceLast"] != 99 {
		t.Fatalf("过了 5 分钟记一条，带上中间错的次数：%v", lines)
	}
}

// 阳性对照：没配地址时不装日志出口，只写 stdout
func TestSetup_NoEndpointNoLogExport(t *testing.T) {
	p, err := Setup(context.Background(), config.TelemetryConfig{ServiceName: "atlhyper-controller"})
	if err != nil || p.Enabled() || logger.Exporting() {
		t.Fatalf("没配地址时不导出日志：%v %v %v", p, err, logger.Exporting())
	}
}

// 经 OTLP 发出的日志不带只写本地的字段（登录名、用户的角色、Agent 的原始错误）：原始错误是 error 类型时也不补 exception.*；
// 对照：用户编号、类别码照发，stdout 照写原来的字段
func TestLogExport_LocalOnlyKeysNotExported(t *testing.T) {
	exp, buf, _ := installForTest(t)
	mod := logger.Module("Auth")
	mod.Info("OIDC 登录成功", "user_id", 7, logger.KeyUsername, "user-a", logger.KeyUserRole, 3)
	mod.Warn("Agent 查询失败", "code", "failed", logger.KeyAgentError, errors.New("agent raw error placeholder"))

	got := exp.all()
	if len(got) != 2 {
		t.Fatalf("应发出 2 条，实际 %d", len(got))
	}
	login, failure := logAttrs(got[0]), logAttrs(got[1])
	for _, a := range []map[string]string{login, failure} {
		for _, k := range []string{logger.KeyUsername, logger.KeyUserRole, logger.KeyAgentError, string(semconv.ExceptionMessageKey), string(semconv.ExceptionTypeKey)} {
			if v, ok := a[k]; ok {
				t.Errorf("%s=%q 不该发出", k, v)
			}
		}
	}
	if login["user_id"] != "7" || failure["code"] != "failed" {
		t.Errorf("用户编号与类别码照发：%v %v", login, failure)
	}
	for _, want := range []string{"username=user-a", "userRole=3", "agentError=\"agent raw error placeholder\""} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("stdout 应照写 %s：%q", want, buf.String())
		}
	}
}
