package ai

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

// 提问里明说了用哪种语言，就用那种；没明说的跟界面语言。模型看到的两处要说同一件事：
// 系统提示词定先后（不随提问与界面变），消息末尾那一行只在没明说时算数
func TestChat_AskedLanguageComesFirst(t *testing.T) {
	ask := func(question, language string) llm.Request {
		llmc := &scriptedLLM{rounds: [][]*llm.Chunk{{text("ok"), done(1, 1)}}}
		s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: &memMsgRepo{}, convRepo: memConvRepo{}, tools: toolkit.NewRegistry(),
			newClient: func(llm.Config) (llm.LLMClient, error) { return llmc, nil }}
		ch, err := s.Chat(context.Background(), &ChatRequest{ConversationID: 7, ClusterID: "c1", Message: question, Language: language,
			Allow: func(string) bool { return true }})
		if err != nil {
			t.Fatal(err)
		}
		for range ch {
		}
		if len(llmc.requests) != 1 {
			t.Fatalf("问了模型 %d 次", len(llmc.requests))
		}
		return *llmc.requests[0]
	}
	explicit := ask("Why did checkout restart? Answer in English.", "zh")
	if want := "提问人在问题里明说了用哪种语言回答的，就用那种语言"; !strings.Contains(explicit.SystemPrompt, want) {
		t.Errorf("系统提示词要写明先后：缺「%s」", want)
	}
	last := explicit.Messages[len(explicit.Messages)-1].Content
	if !strings.HasPrefix(last, "Why did checkout restart? Answer in English.") || !strings.Contains(last, "没有明说用哪种语言回答时，用中文写（提问人的界面语言）") || strings.Contains(last, "回答用中文写") {
		t.Errorf("消息末尾那一行不能盖过明说的语言：%q", last)
	}
	plain := ask("checkout はなぜ再起動した？", "ja")
	if got := plain.Messages[len(plain.Messages)-1].Content; !strings.Contains(got, "没有明说用哪种语言回答时，用日本語写") {
		t.Errorf("没明说的跟界面语言：%q", got)
	}
	if plain.SystemPrompt != explicit.SystemPrompt {
		t.Error("系统提示词不能随提问与界面语言变")
	}
}
