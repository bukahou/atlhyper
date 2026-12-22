package llm

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"AtlHyper/model_v3/apm"
)

type scripted struct {
	chunks []*Chunk
	err    error
}

func (s *scripted) ChatStream(context.Context, *Request) (<-chan *Chunk, error) {
	if s.err != nil {
		return nil, s.err
	}
	return feed(s.chunks...), nil
}
func (s *scripted) Close() error { return nil }

func tracedFor(inner LLMClient) (*tracedClient, *tracetest.SpanRecorder) {
	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec))
	return &tracedClient{inner: inner, tracer: tp.Tracer(TracerName), provider: GenAIProviderName("anthropic"), model: "claude-x"}, rec
}

func attrs(s sdktrace.ReadOnlySpan) map[attribute.Key]attribute.Value {
	m := map[attribute.Key]attribute.Value{}
	for _, kv := range s.Attributes() {
		m[kv.Key] = kv.Value
	}
	return m
}

func TestTracedClient_Done(t *testing.T) {
	c, rec := tracedFor(&scripted{chunks: []*Chunk{
		{Type: ChunkText, Content: "好"},
		{Type: ChunkDone, FinishReason: FinishStop, Usage: &Usage{InputTokens: 1000, OutputTokens: 50, CacheReadInputTokens: 800, ReasoningOutputTokens: 10}},
	}})
	stream, err := c.ChatStream(context.Background(), &Request{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := ReadStream(context.Background(), stream, nil)
	if err != nil || res.Text != "好" || res.Usage.InputTokens != 1000 {
		t.Fatalf("原样转发：%+v %v", res, err)
	}
	spans := rec.Ended()
	if len(spans) != 1 {
		t.Fatalf("一段：%d", len(spans))
	}
	a := attrs(spans[0])
	if spans[0].Name() != "chat claude-x" || a[apm.GenAIAttrOperationName].AsString() != apm.GenAIOpChat ||
		a[apm.GenAIAttrProviderName].AsString() != "anthropic" || a[apm.GenAIAttrRequestModel].AsString() != "claude-x" {
		t.Errorf("段名与属性：%s %v", spans[0].Name(), a)
	}
	if a[apm.GenAIAttrInputTokens].AsInt64() != 1000 || a[apm.GenAIAttrCacheReadInputTokens].AsInt64() != 800 ||
		a[apm.GenAIAttrReasoningOutputTokens].AsInt64() != 10 || a[apm.GenAIAttrFinishReasons].AsStringSlice()[0] != "stop" {
		t.Errorf("用量与停止原因：%v", a)
	}
	if spans[0].Status().Code == codes.Error {
		t.Error("成功的段不标错误")
	}
}

// 失败：记失败类别（不记原文）与失败前已知的用量
func TestTracedClient_Error(t *testing.T) {
	c, rec := tracedFor(&scripted{chunks: []*Chunk{
		{Type: ChunkError, Error: &KindError{Kind: ErrKindRateLimited, Err: errors.New("secret body")}, Usage: &Usage{InputTokens: 7}},
	}})
	stream, _ := c.ChatStream(context.Background(), &Request{})
	if _, err := ReadStream(context.Background(), stream, nil); err == nil {
		t.Fatal("错误原样交出")
	}
	s := rec.Ended()[0]
	a := attrs(s)
	if a[apm.AttrErrorType].AsString() != "rate_limited" || s.Status().Code != codes.Error || s.Status().Description != "rate_limited" {
		t.Errorf("失败类别：%v %+v", a, s.Status())
	}
	if a[apm.GenAIAttrInputTokens].AsInt64() != 7 {
		t.Errorf("失败也记用量：%v", a)
	}

	c, rec = tracedFor(&scripted{err: &HTTPError{StatusCode: 401}})
	if _, err := c.ChatStream(context.Background(), &Request{}); err == nil {
		t.Fatal("建流失败照样返回")
	}
	if attrs(rec.Ended()[0])[apm.AttrErrorType].AsString() != "auth" {
		t.Error("建流失败也记一段")
	}
}

// 没收尾就关了通道：记未完成；转发给调用方的流同样以未完成结束
func TestTracedClient_ClosedWithoutDone(t *testing.T) {
	c, rec := tracedFor(&scripted{chunks: []*Chunk{{Type: ChunkText, Content: "半截"}}})
	stream, _ := c.ChatStream(context.Background(), &Request{})
	if _, err := ReadStream(context.Background(), stream, nil); !errors.Is(err, ErrStreamIncomplete) {
		t.Fatalf("err = %v", err)
	}
	if attrs(rec.Ended()[0])[apm.AttrErrorType].AsString() != "incomplete" {
		t.Error("记未完成")
	}
}

// 第一块回答到达时记一个段事件（只记一次）：AI 应用页的「首个 token 时间」由它算
func TestTracedClient_FirstChunkEvent(t *testing.T) {
	c, rec := tracedFor(&scripted{chunks: []*Chunk{
		{Type: ChunkText, Content: "好"}, {Type: ChunkText, Content: "的"},
		{Type: ChunkDone, FinishReason: FinishStop, Usage: &Usage{InputTokens: 10, OutputTokens: 2}},
	}})
	stream, err := c.ChatStream(context.Background(), &Request{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStream(context.Background(), stream, nil); err != nil {
		t.Fatal(err)
	}
	events := rec.Ended()[0].Events()
	if len(events) != 1 || events[0].Name != apm.AtlHyperEventFirstChunk {
		t.Errorf("只记一次首块事件：%+v", events)
	}
}

// cancelling 先给一段文字，等调用方取消后留下带输入用量的一块再关通道（同 Claude 适配层）
type cancelling struct{}

func (cancelling) ChatStream(ctx context.Context, _ *Request) (<-chan *Chunk, error) {
	ch := make(chan *Chunk, 4)
	go func() {
		defer close(ch)
		ch <- &Chunk{Type: ChunkText, Content: "半"}
		<-ctx.Done()
		ch <- &Chunk{Type: ChunkError, Error: ctx.Err(), Usage: &Usage{InputTokens: 1200}}
	}()
	return ch, nil
}
func (cancelling) Close() error { return nil }

// 用户点停止：这一轮已用的输入照样记进段与读取结果（被打断的也记账）
func TestTracedClient_CancelKeepsUsage(t *testing.T) {
	c, rec := tracedFor(cancelling{})
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := c.ChatStream(ctx, &Request{})
	if err != nil {
		t.Fatal(err)
	}
	res, err := ReadStream(ctx, stream, func(string) { cancel() })
	if !errors.Is(err, context.Canceled) || res.Usage == nil || res.Usage.InputTokens != 1200 {
		t.Errorf("读取结果应带用量：%+v %v", res.Usage, err)
	}
	spans := rec.Ended()
	if len(spans) != 1 || attrs(spans[0])[apm.GenAIAttrInputTokens].AsInt64() != 1200 {
		t.Errorf("段上应记下用量：%v", spans)
	}
}

// 有工具调用、收尾没有明确的停止原因：段记未完成（与读流同一条规则），用量照记；带着停止原因的照常成功
func TestTracedClient_ToolCallsWithoutStopReason(t *testing.T) {
	for _, reason := range []FinishReason{"", FinishToolCalls} {
		c, rec := tracedFor(&scripted{chunks: []*Chunk{
			{Type: ChunkToolCall, ToolCall: &ToolCall{ID: "1", Name: "submit_report", Params: "{}"}},
			{Type: ChunkDone, FinishReason: reason, Usage: &Usage{InputTokens: 12, OutputTokens: 9}},
		}})
		stream, _ := c.ChatStream(context.Background(), &Request{})
		_, err := ReadStream(context.Background(), stream, nil)
		s := rec.Ended()[0]
		a := attrs(s)
		if reason == "" {
			if !errors.Is(err, ErrStopReasonMissing) || a[apm.AttrErrorType].AsString() != "incomplete" || s.Status().Code != codes.Error {
				t.Errorf("没有停止原因：err=%v 段 %v %+v", err, a, s.Status())
			}
		} else if err != nil || s.Status().Code == codes.Error {
			t.Errorf("带停止原因：err=%v 段 %+v", err, s.Status())
		}
		if a[apm.GenAIAttrInputTokens].AsInt64() != 12 || a[apm.GenAIAttrOutputTokens].AsInt64() != 9 {
			t.Errorf("停止原因 %q：用量照记 %v", reason, a)
		}
	}
}
