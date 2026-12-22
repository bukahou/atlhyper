package llm

import (
	"context"
	"errors"
	"testing"
)

func feed(chunks ...*Chunk) <-chan *Chunk {
	ch := make(chan *Chunk, len(chunks))
	for _, c := range chunks {
		ch <- c
	}
	close(ch)
	return ch
}

func TestReadStream_Done(t *testing.T) {
	var texts []string
	got, err := ReadStream(context.Background(), feed(
		&Chunk{Type: ChunkText, Content: "你"},
		&Chunk{Type: ChunkToolCall, ToolCall: &ToolCall{ID: "1", Name: "query_cluster"}},
		&Chunk{Type: ChunkText, Content: "好"},
		&Chunk{Type: ChunkDone, Usage: &Usage{InputTokens: 3, OutputTokens: 2}, ProviderTurn: "turn", FinishReason: FinishToolCalls},
	), func(s string) { texts = append(texts, s) })
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "你好" || len(got.ToolCalls) != 1 || got.Usage.OutputTokens != 2 || got.ProviderTurn != "turn" {
		t.Errorf("结果 = %+v", got)
	}
	if len(texts) != 2 {
		t.Errorf("onText 调用 %d 次，want 2", len(texts))
	}
}

// 通道关了却没有完成标记：是中断，不是正常收尾（半截文字不能当作完整回答）
func TestReadStream_ClosedWithoutDoneIsIncomplete(t *testing.T) {
	got, err := ReadStream(context.Background(), feed(&Chunk{Type: ChunkText, Content: "半截"}), nil)
	if !errors.Is(err, ErrStreamIncomplete) {
		t.Fatalf("err = %v, want ErrStreamIncomplete", err)
	}
	if got.Text != "半截" {
		t.Errorf("已收到的部分应照样返回，实际 %q", got.Text)
	}
}

func TestReadStream_Error(t *testing.T) {
	boom := errors.New("rate limited")
	_, err := ReadStream(context.Background(), feed(&Chunk{Type: ChunkError, Error: boom}), nil)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want rate limited", err)
	}
	_, err = ReadStream(context.Background(), feed(&Chunk{Type: ChunkError}), nil)
	if err == nil {
		t.Fatal("没带具体错误的 ChunkError 也要报错")
	}
}

func TestReadStream_ContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ch := make(chan *Chunk) // 永远不来数据
	_, err := ReadStream(ctx, ch, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// 出错时适配层带回的用量照样交出去：失败的调用也要记账
func TestReadStream_ErrorKeepsUsage(t *testing.T) {
	got, err := ReadStream(context.Background(), feed(
		&Chunk{Type: ChunkError, Error: ErrStreamIncomplete, Usage: &Usage{InputTokens: 900, OutputTokens: 40}},
	), nil)
	if !errors.Is(err, ErrStreamIncomplete) || got.Usage == nil || got.Usage.InputTokens != 900 {
		t.Fatalf("err = %v, usage = %+v", err, got.Usage)
	}
}

// 取消与通道关闭同时发生（适配层收到取消就关通道）：按取消算，不误判成提供商没收尾。
// select 在两边都就绪时随机选，所以多跑几次
func TestReadStream_CancelRacingClose(t *testing.T) {
	for i := 0; i < 200; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		ch := make(chan *Chunk)
		close(ch)
		if _, err := ReadStream(ctx, ch, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("第 %d 次：err = %v, want context.Canceled", i, err)
		}
	}
}

func TestReadStream_FinishReason(t *testing.T) {
	got, err := ReadStream(context.Background(), feed(&Chunk{Type: ChunkDone, FinishReason: FinishLength}), nil)
	if err != nil || got.FinishReason != FinishLength {
		t.Fatalf("停止原因：%+v %v", got, err)
	}
}

// 有工具调用却没有明确的停止原因（没给、或适配层认不出）：按中断，工具不能执行；用量照记
func TestReadStream_ToolCallsWithoutStopReasonIsIncomplete(t *testing.T) {
	got, err := ReadStream(context.Background(), feed(
		&Chunk{Type: ChunkToolCall, ToolCall: &ToolCall{ID: "1", Name: "submit_report", Params: "{}"}},
		&Chunk{Type: ChunkDone, Usage: &Usage{InputTokens: 12, OutputTokens: 9}},
	), nil)
	if !errors.Is(err, ErrStreamIncomplete) || !errors.Is(err, ErrStopReasonMissing) || Classify(err) != ErrKindIncomplete {
		t.Fatalf("err = %v（分类 %q），应为没有停止原因的中断", err, Classify(err))
	}
	if got.Usage == nil || got.Usage.InputTokens+got.Usage.OutputTokens != 21 {
		t.Errorf("用量没照记：%+v", got.Usage)
	}
	if got.FinishReason != "" {
		t.Errorf("中断时不带停止原因：%q", got.FinishReason)
	}
}

// 阳性对照：同样的工具调用带着明确的停止原因照常完成（调工具、正常说完都算明确）；只有文字、没给停止原因的照旧算说完
func TestReadStream_ExplicitStopReasonOrTextOnly(t *testing.T) {
	for _, reason := range []FinishReason{FinishToolCalls, FinishStop} {
		got, err := ReadStream(context.Background(), feed(
			&Chunk{Type: ChunkToolCall, ToolCall: &ToolCall{ID: "1", Name: "submit_report", Params: "{}"}},
			&Chunk{Type: ChunkDone, FinishReason: reason},
		), nil)
		if err != nil || len(got.ToolCalls) != 1 || got.FinishReason != reason {
			t.Errorf("停止原因 %q：%+v %v", reason, got, err)
		}
	}
	got, err := ReadStream(context.Background(), feed(&Chunk{Type: ChunkText, Content: "说完了"}, &Chunk{Type: ChunkDone}), nil)
	if err != nil || got.Text != "说完了" {
		t.Errorf("只有文字：%+v %v", got, err)
	}
}
