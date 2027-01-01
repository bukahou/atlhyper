package ai

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

// 提问的话里带着凭据：发给模型的是换过的（这一次与之后续聊回放都是），库里存原话、读回来也是原话，另说换了几处
func TestChat_CredentialInQuestionReplacedForModelOnly(t *testing.T) {
	const secret = "pa55-placeholder"
	const question = "连不上库：host=db.example.com user=app password=" + secret + " dbname=app，帮我看看"
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{{text("看过了"), done(1, 1)}, {text("还是一样"), done(1, 1)}}}
	msgs := &memMsgRepo{}
	s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: msgs, convRepo: memConvRepo{}, tools: toolkit.NewRegistry(),
		newClient: func(llm.Config) (llm.LLMClient, error) { return llmc, nil }}
	allow := func(string) bool { return true }
	ask := func(message string) (chunks []*ChatChunk) {
		ch, err := s.Chat(context.Background(), &ChatRequest{ConversationID: 7, ClusterID: "c1", Message: message, Allow: allow})
		if err != nil {
			t.Fatal(err)
		}
		for c := range ch {
			chunks = append(chunks, c)
		}
		return chunks
	}

	first, second := ask(question), ask("还有别的吗")
	if len(llmc.requests) != 2 {
		t.Fatalf("问了模型 %d 次", len(llmc.requests))
	}
	for i, req := range llmc.requests {
		sent := req.Messages[0].Content
		if strings.Contains(sent, secret) || !strings.Contains(sent, "password=<REDACTED:dsn_password>") || !strings.Contains(sent, "帮我看看") {
			t.Errorf("第 %d 次发给模型的提问：%q", i+1, sent)
		}
	}
	if first[0].Type != "question" || first[0].Redacted != 1 {
		t.Errorf("流的第一段应说换了几处：%+v", first[0])
	}
	if second[0].Type == "question" {
		t.Errorf("没换时不发这一段：%+v", second[0])
	}

	if msgs.saved[0].Content != question {
		t.Errorf("库里存原话：%q", msgs.saved[0].Content)
	}
	history, err := s.GetMessages(context.Background(), 0, 7, allow)
	if err != nil {
		t.Fatal(err)
	}
	if h := history[0]; h.Content != question || h.Redacted != 1 {
		t.Errorf("读回来是原话、带处数：%+v", h)
	}
	if h := history[1]; h.Role != "assistant" || h.Redacted != 0 {
		t.Errorf("回答不带处数：%+v", h)
	}
}
