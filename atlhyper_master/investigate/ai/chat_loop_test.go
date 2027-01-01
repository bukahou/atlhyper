package ai

import (
	"AtlHyper/atlhyper_master/shared/model"
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

type usageProviderRepo struct {
	database.AIProviderRepository
	mu       sync.Mutex
	calls    int
	tokens   int64
	statuses []statusUpdate // UpdateStatus 的调用记录（按顺序）
}

type statusUpdate struct{ status, message string }

func (r *usageProviderRepo) List(context.Context) ([]*database.AIProvider, error) {
	return []*database.AIProvider{{ID: 1, Name: "p", Provider: "openai", Model: "m", Roles: []string{RoleChat}}}, nil
}
func (r *usageProviderRepo) IncrementUsage(_ context.Context, _ int64, requests, tokens int64, _ float64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls += int(requests)
	r.tokens += tokens
	return nil
}
func (r *usageProviderRepo) UpdateStatus(_ context.Context, _ int64, status, message string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.statuses = append(r.statuses, statusUpdate{status, message})
	return nil
}

type memMsgRepo struct {
	database.AIMessageRepository
	saved []*database.AIMessage
}

func (r *memMsgRepo) Create(_ context.Context, m *database.AIMessage) error {
	r.saved = append(r.saved, m)
	return nil
}
func (r *memMsgRepo) ListByConversation(context.Context, int64) ([]*database.AIMessage, error) {
	return r.saved, nil
}

type memConvRepo struct {
	database.AIConversationRepository
}

func (memConvRepo) GetByID(_ context.Context, id int64) (*database.AIConversation, error) {
	return &database.AIConversation{ID: id}, nil
}
func (memConvRepo) RecordActivity(context.Context, int64, database.AIConversationUsage, time.Time) error {
	return nil
}

func runChatLoop(t *testing.T, rounds ...[]*llm.Chunk) ([]*ChatChunk, *usageProviderRepo, *memMsgRepo) {
	t.Helper()
	providers := &usageProviderRepo{}
	msgs := &memMsgRepo{}
	s := &aiServiceImpl{
		providerRepo: providers,
		msgRepo:      msgs,
		convRepo:     memConvRepo{},
		tools:        toolkit.NewRegistry(),
		newClient: func(llm.Config) (llm.LLMClient, error) {
			return &scriptedLLM{rounds: rounds}, nil
		},
	}
	out := make(chan *ChatChunk, 64)
	s.chatLoop(context.Background(), "c1", 7, testCaller(), nil, out, true)
	close(out)
	var chunks []*ChatChunk
	for c := range out {
		chunks = append(chunks, c)
	}
	return chunks, providers, msgs
}

func chunkTypes(chunks []*ChatChunk) map[string]int {
	types := map[string]int{}
	for _, c := range chunks {
		types[c.Type]++
	}
	return types
}

// 模型的流没有完成标记就断了：报错（不当作完整回答、不发 done、不把半截文字存成最终回答），但用量照样记账
func TestChatLoop_IncompleteStreamIsAnErrorButUsageIsRecorded(t *testing.T) {
	chunks, providers, msgs := runChatLoop(t, []*llm.Chunk{text("半截")})

	types := chunkTypes(chunks)
	if types["error"] != 1 || types["done"] != 0 {
		t.Fatalf("分段类型 = %v, want 1 个 error、0 个 done", types)
	}
	if providers.calls != 1 {
		t.Errorf("用量记账 %d 次，want 1（失败的调用也要记）", providers.calls)
	}
	if want := []statusUpdate{{"error", CodeInterrupted}}; !equalStatuses(providers.statuses, want) {
		t.Errorf("提供商状态更新 = %v, want %v（流没收尾也是提供商侧的失败）", providers.statuses, want)
	}
	for _, m := range msgs.saved {
		if m.Role == "assistant" {
			t.Errorf("半截回答不应存成最终回答: %q", m.Content)
		}
	}
}

func TestChatLoop_CompleteAnswer(t *testing.T) {
	chunks, providers, msgs := runChatLoop(t, []*llm.Chunk{text("一切正常"), done(10, 5)})

	types := chunkTypes(chunks)
	if types["done"] != 1 || types["error"] != 0 {
		t.Fatalf("分段类型 = %v", types)
	}
	if providers.calls != 1 || providers.tokens != 15 {
		t.Errorf("记账 calls=%d tokens=%d, want 1 / 15", providers.calls, providers.tokens)
	}
	if want := []statusUpdate{{"active", ""}}; !equalStatuses(providers.statuses, want) {
		t.Errorf("提供商状态更新 = %v, want %v（成功要清除之前的错误）", providers.statuses, want)
	}
	if len(msgs.saved) != 1 || msgs.saved[0].Content != "一切正常" {
		t.Errorf("最终回答应存一条，实际 %+v", msgs.saved)
	}
}

type fakeRefResolver struct{ got []toolkit.Ref }

func (f *fakeRefResolver) ResolveRefs(_ context.Context, _ string, _ PermissionCheck, refs []toolkit.Ref) model.ChatRefs {
	f.got = refs
	v := 1.0
	return model.ChatRefs{Refs: []model.ChatRef{{Kind: "pod", Namespace: "data", Name: "db-0", Metric: model.ChatRefPodStatus, Value: &v, Points: []float64{}}}, Actions: []model.ChatAction{}}
}

// 成功的工具调用查过的对象：回答结束时取成引用，在 done 之前发 refs，并随最终回答存下；失败的调用不算
func TestChatLoop_Refs(t *testing.T) {
	providers := &usageProviderRepo{}
	msgs := &memMsgRepo{}
	reg := toolkit.NewRegistry()
	type podParams struct {
		Name string `json:"name"`
	}
	reg.Register(toolkit.MustDefine(toolkit.Spec[podParams]{
		Name: "look_pod", Description: "看 Pod", Sensitivity: toolkit.S0Shape,
		Refs: func(p podParams) []toolkit.Ref {
			return []toolkit.Ref{{Kind: toolkit.RefPod, Namespace: "data", Name: p.Name}}
		},
		Handler: func(context.Context, string, podParams) (string, error) { return "ok", nil },
	}))
	resolver := &fakeRefResolver{}
	s := &aiServiceImpl{
		providerRepo: providers, msgRepo: msgs, convRepo: memConvRepo{}, tools: reg, base: testBase(t, reg), refs: resolver,
		newClient: func(llm.Config) (llm.LLMClient, error) {
			return &scriptedLLM{rounds: [][]*llm.Chunk{
				{{Type: llm.ChunkToolCall, ToolCall: &llm.ToolCall{ID: "a", Name: "look_pod", Params: `{"name":"db-0"}`}},
					{Type: llm.ChunkToolCall, ToolCall: &llm.ToolCall{ID: "b", Name: "look_pod", Params: `{"bad":1}`}}, done(1, 1)},
				{text("db-0 在反复重启"), done(1, 1)},
			}}, nil
		},
	}
	out := make(chan *ChatChunk, 64)
	s.chatLoop(context.Background(), "c1", 7, testCaller(), nil, out, true)
	close(out)
	var order []string
	var refs *model.ChatRefs
	for c := range out {
		order = append(order, c.Type)
		if c.Type == "refs" {
			refs = c.Refs
		}
	}
	if len(resolver.got) != 1 || resolver.got[0].Name != "db-0" {
		t.Fatalf("只有成功的调用算引用：%+v", resolver.got)
	}
	if refs == nil || len(refs.Refs) != 1 {
		t.Fatalf("发了 refs：%v", order)
	}
	if n := len(order); n < 2 || order[n-2] != "refs" || order[n-1] != "done" {
		t.Errorf("refs 紧挨在 done 之前：%v", order)
	}
	last := msgs.saved[len(msgs.saved)-1]
	if last.Role != "assistant" || last.Content != "db-0 在反复重启" || storedRefs(last) == nil || storedRefs(last).Refs[0].Name != "db-0" {
		t.Errorf("引用随最终回答存下：%+v", last)
	}
	if m := testToMessage(last); m.Refs == nil {
		t.Error("读回消息时带上引用")
	}
}

// 工具轮次用尽：之后那次请求照旧带同一份工具清单（中途换清单会让之前的思考块失效）；模型还调工具时不执行、回「已用完」再要一次结论
func TestChatLoop_ToolsUnchangedAfterBudgetSpent(t *testing.T) {
	reg := toolkit.NewRegistry()
	type podParams struct {
		Name string `json:"name"`
	}
	executed := 0
	reg.Register(toolkit.MustDefine(toolkit.Spec[podParams]{
		Name: "look_pod", Description: "看 Pod", Sensitivity: toolkit.S0Shape,
		Handler: func(context.Context, string, podParams) (string, error) { executed++; return "ok", nil },
	}))
	call := func(id string) []*llm.Chunk {
		return []*llm.Chunk{{Type: llm.ChunkToolCall, ToolCall: &llm.ToolCall{ID: id, Name: "look_pod", Params: `{"name":"db-0"}`}}, done(1, 1)}
	}
	rounds := [][]*llm.Chunk{}
	for i := 0; i < maxToolRounds; i++ {
		rounds = append(rounds, call(fmt.Sprintf("r%d", i)))
	}
	rounds = append(rounds, call("extra"), []*llm.Chunk{text("db-0 在反复重启"), done(1, 1)})
	llmc := &scriptedLLM{rounds: rounds}
	msgs := &memMsgRepo{}
	s := &aiServiceImpl{providerRepo: &usageProviderRepo{}, msgRepo: msgs, convRepo: memConvRepo{}, tools: reg, base: testBase(t, reg),
		newClient: func(llm.Config) (llm.LLMClient, error) { return llmc, nil }}
	out := make(chan *ChatChunk, 128)
	s.chatLoop(context.Background(), "c1", 7, testCaller(), nil, out, true)
	close(out)
	refused := 0
	for c := range out {
		if c.Type == "tool_result" && c.Content == toolBudgetSpent {
			refused++
		}
	}
	if len(llmc.requests) != maxToolRounds+2 {
		t.Fatalf("请求次数 %d", len(llmc.requests))
	}
	for i, req := range llmc.requests {
		if len(req.Tools) != len(llmc.requests[0].Tools) || len(req.Tools) == 0 {
			t.Errorf("第 %d 次请求的工具清单变了：%d 个", i+1, len(req.Tools))
		}
	}
	if executed != maxToolRounds || refused != 1 {
		t.Errorf("用尽后的调用不执行：executed=%d refused=%d", executed, refused)
	}
	if last := msgs.saved[len(msgs.saved)-1]; last.Role != "assistant" || last.Content != "db-0 在反复重启" {
		t.Errorf("最终回答：%+v", last)
	}
}
