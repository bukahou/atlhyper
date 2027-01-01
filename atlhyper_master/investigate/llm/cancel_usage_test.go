package llm

import (
	"context"
	"testing"
	"testing/synctest"
)

// streamingLLM 按适配层的写法发流：开头就知道输入用量（像 Claude），之后不停地发文字，取消后按约定退出
type streamingLLM struct{ known *Usage }

func (s streamingLLM) ChatStream(ctx context.Context, _ *Request) (<-chan *Chunk, error) {
	ch := make(chan *Chunk, 32)
	go func() {
		defer close(ch)
		for SendChunkKnowing(ctx, ch, &Chunk{Type: ChunkText, Content: "字"}, s.known) {
		}
	}()
	return ch, nil
}

func (streamingLLM) Close() error { return nil }

// 用户停止时页面收得慢、各级缓冲都满着：开头已知的输入用量照样带回来（被打断的调用也计费）
func TestCancel_KnownUsageSurvivesFullBuffers(t *testing.T) {
	for range 20 { // 取消与缓冲腾出位置的先后每次不同
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			stream, err := instrument(streamingLLM{known: &Usage{InputTokens: 700}}, Config{}).ChatStream(ctx, &Request{})
			if err != nil {
				t.Fatal(err)
			}
			first := true
			res, err := ReadStream(ctx, stream, func(string) {
				if first {
					first = false
					synctest.Wait() // 等前面各级都写满
					cancel()
				}
			})
			if Classify(err) != ErrKindCanceled {
				t.Fatalf("应按取消算：%v", err)
			}
			if res.Usage == nil || res.Usage.InputTokens != 700 {
				t.Fatalf("已知的用量丢了：%+v", res.Usage)
			}
		})
	}
}

// 收尾的那一块与取消同时到：里面的用量不丢
func TestSendChunk_CanceledKeepsUsageOfChunk(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 50 { // 两个分支都就绪时随机选
		ch := make(chan *Chunk, 1)
		SendChunk(ctx, ch, &Chunk{Type: ChunkDone, Usage: &Usage{OutputTokens: 9}})
		if got := <-ch; got.Usage == nil || got.Usage.OutputTokens != 9 {
			t.Fatalf("用量丢了：%+v", got)
		}
	}
}
