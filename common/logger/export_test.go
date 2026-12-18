package logger

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// captureHandler 记下收到的每条记录与它的 ctx（出口的替身）
type captureHandler struct {
	mu      *sync.Mutex
	records *[]capturedRecord
	attrs   []slog.Attr
}

type capturedRecord struct {
	ctx    context.Context
	record slog.Record
	attrs  []slog.Attr // WithAttrs 带进来的（如 module）
}

func newCaptureHandler() *captureHandler {
	return &captureHandler{mu: &sync.Mutex{}, records: &[]capturedRecord{}}
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureHandler) Handle(ctx context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	*h.records = append(*h.records, capturedRecord{ctx: ctx, record: r, attrs: h.attrs})
	return nil
}
func (h *captureHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &captureHandler{mu: h.mu, records: h.records, attrs: append(append([]slog.Attr(nil), h.attrs...), attrs...)}
}
func (h *captureHandler) WithGroup(string) slog.Handler { return h }

func (h *captureHandler) all() []capturedRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]capturedRecord(nil), *h.records...)
}

func resetExportForTest(t *testing.T) {
	t.Helper()
	resetForTest()
	t.Cleanup(func() {
		mu.Lock()
		export = nil
		defaultLogger = nil
		currentConfig = Config{}
		mu.Unlock()
	})
}

type ctxMarker struct{}

// 带 ctx 的写法把 ctx 交到出口（出口从里面取链路的段）；module 等附加字段照带
func TestModule_ContextMethodsPassCtxToExport(t *testing.T) {
	resetExportForTest(t)
	var buf bytes.Buffer
	Init(Config{Level: "debug", Format: "text", Output: &buf})
	exp := newCaptureHandler()
	SetExport(exp)

	ctx := context.WithValue(context.Background(), ctxMarker{}, "req")
	mod := Module("Gateway")
	mod.InfoContext(ctx, "info")
	mod.WarnContext(ctx, "warn")
	mod.ErrorContext(ctx, "error")

	got := exp.all()
	if len(got) != 3 {
		t.Fatalf("出口应收到 3 条，实际 %d", len(got))
	}
	for _, r := range got {
		if r.ctx.Value(ctxMarker{}) != "req" {
			t.Errorf("%q 没把调用方的 ctx 交给出口", r.record.Message)
		}
		if len(r.attrs) == 0 || r.attrs[0].Key != "module" || r.attrs[0].Value.String() != "Gateway" {
			t.Errorf("%q 的附加字段：%v", r.record.Message, r.attrs)
		}
	}
}

// 阳性对照：装了出口之后 stdout 一字不差（与没装时同一行），出口去掉后照旧只写 stdout
func TestSetExport_StdoutUnchanged(t *testing.T) {
	resetExportForTest(t)
	write := func() string {
		var buf bytes.Buffer
		Init(Config{Level: "info", Format: "json", Output: &buf})
		Module("Processor").InfoContext(context.Background(), "快照处理完成", "cluster", "cluster-a", "pods", 3)
		line := buf.String()
		// 时间每次不同，只比时间之后的部分
		_, rest, _ := strings.Cut(line, `"level"`)
		return rest
	}
	without := write()
	SetExport(newCaptureHandler())
	with := write()
	if without == "" || with != without {
		t.Errorf("装出口前后 stdout 应相同：\n%q\n%q", without, with)
	}
	if !Exporting() {
		t.Fatal("装上之后 Exporting 应为真")
	}
	SetExport(nil)
	if Exporting() || write() != without {
		t.Error("去掉出口后照旧只写 stdout")
	}
}

// 出口只收 INFO 及以上：配成 debug 时调试日志只留在 stdout；配成 warn 时出口也跟着 warn
func TestSetExport_LevelFloor(t *testing.T) {
	resetExportForTest(t)
	var buf bytes.Buffer
	Init(Config{Level: "debug", Format: "text", Output: &buf})
	exp := newCaptureHandler()
	SetExport(exp)
	mod := Module("X")
	mod.Debug("调试")
	mod.Info("信息")
	if !strings.Contains(buf.String(), "调试") {
		t.Fatalf("配成 debug 时 stdout 有调试日志：%q", buf.String())
	}
	if got := exp.all(); len(got) != 1 || got[0].record.Message != "信息" {
		t.Errorf("出口不收调试日志：%v", got)
	}

	exp2 := newCaptureHandler()
	SetExport(exp2)
	Init(Config{Level: "warn", Format: "text", Output: &buf})
	mod.Info("信息2")
	mod.Warn("警告")
	if got := exp2.all(); len(got) != 1 || got[0].record.Message != "警告" {
		t.Errorf("出口不低于配置的级别，且重新 Init 后出口还在：%v", got)
	}
}
