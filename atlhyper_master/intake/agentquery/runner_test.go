package agentquery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger/loggertest"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

type fakeCommands struct {
	mu    sync.Mutex
	calls int
	res   *command.Result
	err   error
}

func (f *fakeCommands) ExecuteCommandSync(_ context.Context, _ *model.CreateCommandRequest, _ time.Duration) (*command.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.res, f.err
}

func okQuery() command.QueryMetricsParams {
	return command.QueryMetricsParams{SubAction: command.MetricsGetRuntime, Service: "checkout"}
}

func TestRun_CachesSuccess(t *testing.T) {
	cmds := &fakeCommands{res: &command.Result{Success: true, Output: `{"x":1}`}}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	r := NewAgentQueryRunner(cmds)
	r.now = func() time.Time { return now }
	for i := 0; i < 2; i++ {
		raw, err := r.Run(context.Background(), "c1", command.ActionQueryMetrics, okQuery(), time.Minute)
		if err != nil || string(raw) != `{"x":1}` {
			t.Fatalf("%s %v", raw, err)
		}
	}
	if cmds.calls != 1 {
		t.Errorf("缓存期内只发一条指令：%d", cmds.calls)
	}
	now = now.Add(2 * time.Minute)
	if _, err := r.Run(context.Background(), "c1", command.ActionQueryMetrics, okQuery(), time.Minute); err != nil || cmds.calls != 2 {
		t.Errorf("过期后重新查：%d %v", cmds.calls, err)
	}
	if _, err := r.Run(context.Background(), "c2", command.ActionQueryMetrics, okQuery(), time.Minute); err != nil || cmds.calls != 3 {
		t.Errorf("别的集群不共用：%d", cmds.calls)
	}
}

func TestRun_Failures(t *testing.T) {
	cmds := &fakeCommands{res: &command.Result{Success: false, Code: command.CodeTimeout, Error: "select ... secret"}}
	r := NewAgentQueryRunner(cmds)
	_, err := r.Run(context.Background(), "c1", command.ActionQueryMetrics, okQuery(), time.Minute)
	var agentErr *AgentError
	if !errors.As(err, &agentErr) || agentErr.Code != command.CodeTimeout {
		t.Fatalf("Agent 失败带类别：%v", err)
	}
	if err != nil && strings.Contains(err.Error(), "secret") {
		t.Error("原始错误不往外传")
	}
	if _, err := r.Run(context.Background(), "c1", command.ActionQueryMetrics, okQuery(), time.Minute); err == nil || cmds.calls != 2 {
		t.Errorf("失败不缓存：%d", cmds.calls)
	}
	cmds.res = &command.Result{Success: false, Code: "weird"}
	if _, err := r.Run(context.Background(), "c1", command.ActionQueryMetrics, okQuery(), 0); !errors.As(err, &agentErr) || agentErr.Code != command.CodeFailed {
		t.Errorf("不认识的类别按失败：%v", err)
	}
	if _, err := r.Run(context.Background(), "c1", command.ActionQueryMetrics, command.QueryMetricsParams{SubAction: "drop"}, 0); !errors.Is(err, ErrInvalidQuery) {
		t.Errorf("参数不合格不发指令：%v", err)
	}
	cmds.err, cmds.res = model.ErrClusterOffline, nil
	if _, err := r.Run(context.Background(), "c1", command.ActionQueryMetrics, okQuery(), 0); !errors.Is(err, model.ErrClusterOffline) {
		t.Errorf("指令错误原样往上：%v", err)
	}
}

// 没有装遥测的集群：定时的检测每分钟都会问到，不当失败记进日志（查询本身照样报出类别）
func TestRun_NotConfiguredIsNotLogged(t *testing.T) {
	exported, _ := loggertest.CaptureExport(t)
	cmds := &fakeCommands{res: &command.Result{Success: false, CommandID: "cmd-1", Code: command.CodeNotConfigured}}
	var failed *AgentError
	if _, err := NewAgentQueryRunner(cmds).Run(context.Background(), "cluster-a", command.ActionQueryMetrics, okQuery(), time.Minute); !errors.As(err, &failed) || failed.Code != command.CodeNotConfigured {
		t.Fatalf("应当报出没有接入：%v", err)
	}
	if rec, ok := exported.Find("Station 查询失败"); ok && rec.Level > slog.LevelDebug {
		t.Errorf("不该按失败记：%v", rec.Level)
	}
}

// Agent 的原始错误只写本地日志，⛔ 不交给导出（导出的日志进共用的存储）；对照：类别码照发，本地日志里有原始错误
func TestRun_AgentRawErrorStaysLocal(t *testing.T) {
	exported, local := loggertest.CaptureExport(t)
	const raw = "agent raw error placeholder"
	cmds := &fakeCommands{res: &command.Result{Success: false, CommandID: "cmd-1", Code: command.CodeTimeout, Error: raw}}
	if _, err := NewAgentQueryRunner(cmds).Run(context.Background(), "cluster-a", command.ActionQueryMetrics, okQuery(), time.Minute); err == nil {
		t.Fatal("Agent 失败应报错")
	}
	rec, ok := exported.Find("Station 查询失败")
	if !ok {
		t.Fatal("失败应记一条日志")
	}
	for k, v := range rec.Attrs {
		if strings.Contains(v, raw) {
			t.Errorf("导出的 %s 带着原始错误：%q", k, v)
		}
	}
	if rec.Attrs["code"] != command.CodeTimeout || rec.Attrs["cluster"] != "cluster-a" {
		t.Errorf("类别码与集群照发：%v", rec.Attrs)
	}
	if !strings.Contains(local.String(), raw) {
		t.Errorf("本地日志照写原始错误：%q", local.String())
	}
}

type slowCommands struct{ release chan struct{} }

func (s *slowCommands) ExecuteCommandSync(context.Context, *model.CreateCommandRequest, time.Duration) (*command.Result, error) {
	<-s.release
	return &command.Result{Success: true, Output: `{}`}, nil
}

// 调用方的期限到了就不再等（共享的那条指令照常跑完，结果给别的调用方）
func TestRun_CallerDeadline(t *testing.T) {
	cmds := &slowCommands{release: make(chan struct{})}
	defer close(cmds.release)
	r := NewAgentQueryRunner(cmds)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := r.Run(ctx, "c1", command.ActionQueryMetrics, okQuery(), time.Minute)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > time.Second {
		t.Errorf("到期就返回：%v %s", err, time.Since(start))
	}
}

func TestRun_Unmarshal(t *testing.T) {
	cmds := &fakeCommands{res: &command.Result{Success: true, Output: `{"x":2}`}}
	r := NewAgentQueryRunner(cmds)
	var out struct{ X int }
	if err := r.RunInto(context.Background(), "c1", command.ActionQueryMetrics, okQuery(), 0, &out); err != nil || out.X != 2 {
		t.Errorf("%+v %v", out, err)
	}
	cmds.res = &command.Result{Success: true, Output: `not json`}
	if err := r.RunInto(context.Background(), "c1", command.ActionQueryMetrics, okQuery(), 0, &out); err == nil {
		t.Error("解析失败要报错")
	}
}

// 查询错误分成三类：Agent 不在线、超时（等结果超时、调用方期限、Agent 那边的查询超时）、其余
func TestFailureOf(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("建指令: %w", model.ErrClusterOffline), FailureOffline},
		{fmt.Errorf("wait: %w", mq.ErrWaitTimeout), FailureTimeout},
		{fmt.Errorf("wait: %w", mq.ErrNotDelivered), FailureTimeout},
		{context.DeadlineExceeded, FailureTimeout},
		{&AgentError{Code: command.CodeTimeout}, FailureTimeout},
		{fmt.Errorf("x: %w", &AgentError{Code: command.CodeUnavailable}), FailureOther},
		{errors.New("解析失败"), FailureOther},
	} {
		if got := FailureOf(c.err); got != c.want {
			t.Errorf("%v：%s，want %s", c.err, got, c.want)
		}
	}
}

// gatedRunner 放行之前一直等着，记下发了几条
type gatedRunner struct {
	calls atomic.Int32
	open  chan struct{}
}

func (g *gatedRunner) ExecuteCommandSync(context.Context, *model.CreateCommandRequest, time.Duration) (*command.Result, error) {
	g.calls.Add(1)
	<-g.open
	return &command.Result{Success: true, Output: `[]`}, nil
}

// 几个人同时要同一份：只有真去查的那一次下面有 Agent 的各段，别的标明是共用的、链到那一次；共用过一小段时间的结果不记段
func TestRun_SpansShowWhoAsked(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	tracer = tp.Tracer("test")
	t.Cleanup(func() { tracer = otel.Tracer("AtlHyper/agentquery") })
	g := &gatedRunner{open: make(chan struct{})}
	r := NewAgentQueryRunner(g)
	q := command.QueryTracesParams{SubAction: command.TraceTopology, TimeWindow: command.TimeWindow{Since: "60m"}}
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if _, err := r.Run(context.Background(), "c1", command.ActionQueryTraces, q, time.Minute); err != nil {
				t.Error(err)
			}
		})
	}
	time.Sleep(50 * time.Millisecond)
	close(g.open)
	wg.Wait()
	if _, err := r.Run(context.Background(), "c1", command.ActionQueryTraces, q, time.Minute); err != nil {
		t.Fatal(err)
	}
	if g.calls.Load() != 1 {
		t.Errorf("发了 %d 条指令", g.calls.Load())
	}
	asked, shared := 0, 0
	for _, s := range rec.Ended() {
		if s.Name() != "query query_traces.get_topology" {
			t.Errorf("段名 %q", s.Name())
		}
		for _, a := range s.Attributes() {
			if a.Key == apm.AtlHyperAttrQueryShared && a.Value.AsBool() {
				shared++
				if len(s.Links()) != 1 {
					t.Error("共用的应链到真去查的那一次")
				}
			} else if a.Key == apm.AtlHyperAttrQueryShared {
				asked++
			}
		}
	}
	if asked != 1 || shared != 2 || len(rec.Ended()) != 3 {
		t.Errorf("真去查的 %d 段、共用的 %d 段、一共 %d 段", asked, shared, len(rec.Ended()))
	}
}
