package operations

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/intake/mq/memory"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/command"
)

type alwaysOnline struct{}

func (alwaysOnline) IsClusterOnline(string) bool { return true }

func (alwaysOnline) GetSnapshot(string) (*cluster.ClusterSnapshot, error) {
	return &cluster.ClusterSnapshot{}, nil
}

// recordedSpans 装上只记在内存里的链路，返回取全部已结束的段的函数
func recordedSpans(t *testing.T) func() map[string]sdktrace.ReadOnlySpan {
	t.Helper()
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	before := otel.GetTracerProvider()
	otel.SetTracerProvider(tp)
	tracer = tp.Tracer("test")
	t.Cleanup(func() { otel.SetTracerProvider(before); tracer = otel.Tracer("AtlHyper/commands") })
	return func() map[string]sdktrace.ReadOnlySpan {
		out := map[string]sdktrace.ReadOnlySpan{}
		for _, s := range rec.Ended() {
			out[s.Name()] = s
		}
		return out
	}
}

const secretText = "alice@example.com"

func traceQuery() *model.CreateCommandRequest {
	return &model.CreateCommandRequest{ClusterID: "c1", Action: command.ActionQueryLogs, Source: command.SourceWeb,
		Params: command.QueryLogsParams{SubAction: command.LogsHistogram, Query: secretText, Kind: command.LogKindAll}.ToParams()}
}

// 一条查询在请求的链路里看得出：排队多久、Agent 上多久、ClickHouse 等空位多久、哪条查询慢；段名与属性不带用户写的内容
func TestExecuteCommandSync_SpansPerStep(t *testing.T) {
	spans := recordedSpans(t)
	bus := memory.NewMemoryBus()
	svc := NewCommandService(bus, newHistoryTable(), alwaysOnline{})
	const queued, wait, run = 60 * time.Millisecond, 30 * time.Millisecond, 40 * time.Millisecond
	go func() {
		time.Sleep(queued) // 前面还有别的在跑，过一会儿才来取
		cmd, _ := bus.WaitCommand(context.Background(), "c1", mq.TopicOps, time.Second)
		time.Sleep(wait + run + 10*time.Millisecond)
		_, _ = bus.AckCommand("c1", cmd.ID, &command.Result{CommandID: cmd.ID, Success: true, Timing: &command.Timing{Queries: []command.QueryTiming{
			{Operation: "SELECT", Table: "otel_logs", Offset: time.Millisecond, Wait: wait, Run: run}}}})
	}()
	ctx, request := tracer.Start(context.Background(), "GET /api/v2/observe/logs/histogram")
	if _, err := svc.ExecuteCommandSync(ctx, traceQuery(), 2*time.Second); err != nil {
		t.Fatal(err)
	}
	request.End()
	got := spans()
	length := func(name string, atLeast, atMost time.Duration, parent string) {
		t.Helper()
		s, ok := got[name]
		if !ok {
			t.Fatalf("没有 %q 这一段：%v", name, got)
		}
		if d := s.EndTime().Sub(s.StartTime()); d < atLeast || d > atMost {
			t.Errorf("%s 长 %v，应在 %v 到 %v", name, d, atLeast, atMost)
		}
		if s.Parent().SpanID() != got[parent].SpanContext().SpanID() {
			t.Errorf("%s 应在 %s 下面", name, parent)
		}
	}
	length("queue query_logs.histogram", queued-5*time.Millisecond, 10*queued, "GET /api/v2/observe/logs/histogram")
	length("execute query_logs.histogram", wait+run, time.Second, "GET /api/v2/observe/logs/histogram")
	length("wait clickhouse", wait, wait+time.Millisecond, "execute query_logs.histogram")
	length("SELECT otel_logs", run, run+time.Millisecond, "execute query_logs.histogram")
	if a, b := got["wait clickhouse"], got["SELECT otel_logs"]; b.StartTime().Before(a.EndTime()) {
		t.Error("等到空位之后才发查询")
	}
	for name, s := range got {
		if strings.Contains(fmt.Sprint(name, s.Attributes(), s.Events(), s.Status()), secretText) {
			t.Errorf("%s 带了用户写的内容：%v", name, s.Attributes())
		}
	}
}

// 没被取走就到了上限：只有排队那一段，标明没送到；不在链路里的（后台任务）不记
func TestExecuteCommandSync_SpansWhenNotDelivered(t *testing.T) {
	spans := recordedSpans(t)
	svc := NewCommandService(memory.NewMemoryBus(), newHistoryTable(), alwaysOnline{})
	if _, err := svc.ExecuteCommandSync(context.Background(), traceQuery(), time.Millisecond); err == nil {
		t.Fatal("应超时")
	}
	if got := spans(); len(got) != 0 {
		t.Errorf("不在链路里的不记：%v", got)
	}
	ctx, request := tracer.Start(context.Background(), "request")
	_, _ = svc.ExecuteCommandSync(ctx, traceQuery(), 10*time.Millisecond)
	request.End()
	got := spans()
	q, ok := got["queue query_logs.histogram"]
	if len(got) != 2 || !ok || q.Status().Description != "not_delivered" {
		t.Errorf("应只有排队一段、标明没送到：%v", got)
	}
}

// 等的人走了：那一段写明是取消，不标出错
func TestExecuteCommandSync_SpansWhenCallerLeft(t *testing.T) {
	spans := recordedSpans(t)
	svc := NewCommandService(memory.NewMemoryBus(), newHistoryTable(), alwaysOnline{})
	ctx, leave := context.WithCancel(context.Background())
	ctx, request := tracer.Start(ctx, "request")
	time.AfterFunc(10*time.Millisecond, leave)
	if _, err := svc.ExecuteCommandSync(ctx, traceQuery(), 2*time.Second); err == nil {
		t.Fatal("走了应返回取消")
	}
	request.End()
	q, ok := spans()["queue query_logs.histogram"]
	if !ok || q.Status().Code != codes.Unset || !strings.Contains(fmt.Sprint(q.Attributes()), waitCanceled) {
		t.Errorf("不算出错，写明是取消：%+v", q)
	}
}
