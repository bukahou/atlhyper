package ai

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

// 提问时带上现在的时刻与设备的时区：只附在这一次发给模型的用户消息里；⛔ 不落库，⛔ 不进系统提示词（提示词逐字稳定）
func TestChat_DeviceTimeZoneOnlyInModelMessage(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatal(err)
	}
	ask := func(loc *time.Location) (*scriptedLLM, *memMsgRepo) {
		llmc := &scriptedLLM{rounds: [][]*llm.Chunk{{text("好"), done(1, 1)}}}
		msgs := &memMsgRepo{}
		s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: msgs, convRepo: memConvRepo{}, tools: toolkit.NewRegistry(),
			newClient: func(llm.Config) (llm.LLMClient, error) { return llmc, nil }}
		ch, err := s.Chat(context.Background(), &ChatRequest{ConversationID: 7, ClusterID: "c1", Message: "最近一小时有事件吗", TimeZone: loc,
			Allow: func(string) bool { return true }})
		if err != nil {
			t.Fatal(err)
		}
		for range ch {
		}
		return llmc, msgs
	}

	llmc, msgs := ask(tokyo)
	if len(llmc.requests) != 1 {
		t.Fatalf("问了模型 %d 次", len(llmc.requests))
	}
	req := llmc.requests[0]
	last := req.Messages[len(req.Messages)-1]
	if last.Role != "user" || !strings.HasPrefix(last.Content, "最近一小时有事件吗") || !strings.Contains(last.Content, "Asia/Tokyo") || !strings.Contains(last.Content, "UTC+09:00") {
		t.Errorf("发给模型的这条消息要带上时区：%q", last.Content)
	}
	if req.SystemPrompt != prompts.BuildChatPrompt(MaxToolCallsPerRound) {
		t.Error("系统提示词不能随时区变")
	}
	if len(msgs.saved) == 0 || msgs.saved[0].Role != "user" || msgs.saved[0].Content != "最近一小时有事件吗" {
		t.Errorf("存下来的用户消息只有原话：%+v", msgs.saved)
	}

	plain, _ := ask(nil)
	if got := plain.requests[0].Messages[len(plain.requests[0].Messages)-1].Content; !strings.HasPrefix(got, "最近一小时有事件吗") || !strings.Contains(got, "（UTC+00:00）") {
		t.Errorf("没带时区时也给现在的时刻，按 UTC 写明：%q", got)
	}
}
