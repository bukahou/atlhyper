package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// ==================== 库与记账 ====================

type rigMessages struct {
	database.AIMessageRepository
	r *loopRig
}

func (m rigMessages) Create(ctx context.Context, msg *database.AIMessage) error {
	if err := ctx.Err(); err != nil {
		return err // 真的库也是这样：上下文结束了就写不进去
	}
	m.r.mu.Lock()
	defer m.r.mu.Unlock()
	if m.r.failSave != nil && m.r.failSave(msg) {
		return errors.New("库写不进去")
	}
	msg.ID = int64(len(m.r.history) + 1)
	m.r.history = append(m.r.history, msg)
	return nil
}

func (m rigMessages) ListByConversation(context.Context, int64) ([]*database.AIMessage, error) {
	m.r.mu.Lock()
	defer m.r.mu.Unlock()
	return append([]*database.AIMessage(nil), m.r.history...), nil
}

type rigConversations struct {
	database.AIConversationRepository
	r *loopRig
}

func (c rigConversations) GetByID(_ context.Context, id int64) (*database.AIConversation, error) {
	return &database.AIConversation{ID: id, UserID: 7, ClusterID: "c1"}, nil
}

func (c rigConversations) RecordActivity(ctx context.Context, _ int64, u database.AIConversationUsage, _ time.Time) error {
	if u == (database.AIConversationUsage{}) {
		return ctx.Err() // 只更新消息数与最后提问时刻，不是记账
	}
	c.r.bill(ctx, "对话累计 "+asLine(u))
	return ctx.Err()
}

type rigBudgets struct {
	database.AIRoleBudgetRepository
	r *loopRig
}

func (rigBudgets) Get(context.Context, string) (*database.AIRoleBudget, error) { return nil, nil }
func (b rigBudgets) IncrementUsage(ctx context.Context, role string, u database.AIBudgetUsage) error {
	b.r.bill(ctx, "角色额度 "+role+" "+asLine(u))
	return ctx.Err()
}

type rigProviders struct {
	database.AIProviderRepository
	r *loopRig
}

func (p rigProviders) List(context.Context) ([]*database.AIProvider, error) {
	return []*database.AIProvider{{ID: 1, Name: "主用", Provider: "openai", Model: "m", ContextWindowOverride: p.r.window, Roles: []string{RoleChat, RoleAnalysis, RoleBackground}}}, nil
}

func (p rigProviders) IncrementUsage(ctx context.Context, id, requests, tokens int64, _ float64) error {
	p.r.bill(ctx, fmt.Sprintf("提供商累计 调用 %d token %d", requests, tokens))
	return ctx.Err()
}

func (p rigProviders) UpdateStatus(_ context.Context, _ int64, status, message string) error {
	p.r.mu.Lock()
	defer p.r.mu.Unlock()
	p.r.statuses = append(p.r.statuses, strings.TrimSpace(status+" "+message))
	return nil
}

func (r *loopRig) bill(ctx context.Context, line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ctx.Err() != nil {
		line += "（没记进去：上下文已结束）"
	}
	r.bills = append(r.bills, line)
}

type rigRefs struct{}

func (rigRefs) ResolveRefs(_ context.Context, _ string, _ PermissionCheck, refs []toolkit.Ref) model.ChatRefs {
	out := model.ChatRefs{Refs: []model.ChatRef{}, Actions: []model.ChatAction{}}
	for _, r := range refs {
		out.Refs = append(out.Refs, model.ChatRef{Kind: string(r.Kind), Namespace: r.Namespace, Name: r.Name, Points: []float64{}})
	}
	return out
}

// ==================== 工具 ====================

type rigParams struct {
	Name    string `json:"name,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
}

// rigTools 各种结果的工具各一个：成功（带引用）、内容档、凭据档（不执行）、带图、要等一会儿（像经 Agent 的指令）、很长的结果
func rigTools() *toolkit.Registry {
	reg := toolkit.NewRegistry()
	add := func(name string, s toolkit.Sensitivity, handle func(ctx context.Context, p rigParams) (string, error)) {
		spec := toolkit.Spec[rigParams]{Name: name, Description: "测试用 " + name, Permission: toolkit.PermAIOpsRead, Sensitivity: s,
			Handler: func(ctx context.Context, _ string, p rigParams) (string, error) { return handle(ctx, p) }}
		if name == "look_pod" {
			spec.Refs = func(p rigParams) []toolkit.Ref {
				return []toolkit.Ref{{Kind: toolkit.RefPod, Namespace: "shop", Name: p.Name}}
			}
		}
		if s == toolkit.S2Credential {
			spec.Label = toolkit.LabelContainerLogs
		}
		reg.Register(toolkit.MustDefine(spec))
	}
	add("look_pod", toolkit.S0Shape, func(_ context.Context, p rigParams) (string, error) {
		if p.Name == "missing" {
			return "", fmt.Errorf("%w：Pod shop/missing", toolkit.ErrNotFound)
		}
		return p.Name + " Running，2026-12-01T03:00:00Z 启动", nil
	})
	add("read_config", toolkit.S1Content, func(context.Context, rigParams) (string, error) { return "LOG_LEVEL=debug", nil })
	add("show_trend", toolkit.S0Shape, func(context.Context, rigParams) (string, error) {
		return toolkit.WithFigure("图已给出：CPU 平稳", map[string]any{"kind": "line", "points": []int{1, 2}})
	})
	add("wait_agent", toolkit.S0Shape, func(ctx context.Context, p rigParams) (string, error) {
		select {
		case <-time.After(time.Duration(p.Seconds) * time.Second):
			return "Agent 回了", nil
		case <-ctx.Done():
			return "", fmt.Errorf("等 Agent 的结果: %w", ctx.Err())
		}
	})
	add("read_secret", toolkit.S2Credential, func(context.Context, rigParams) (string, error) { return "不该执行", nil })
	add("long_text", toolkit.S0Shape, func(context.Context, rigParams) (string, error) { return strings.Repeat("字", 40000), nil })
	return reg
}

func (r *loopRig) service(t *testing.T) *aiServiceImpl {
	reg := rigTools()
	return &aiServiceImpl{providerRepo: rigProviders{r: r}, budgetRepo: rigBudgets{r: r}, msgRepo: rigMessages{r: r}, convRepo: rigConversations{r: r},
		tools: reg, base: testBase(t, reg), refs: rigRefs{}, newClient: func(llm.Config) (llm.LLMClient, error) { return r, nil }}
}
