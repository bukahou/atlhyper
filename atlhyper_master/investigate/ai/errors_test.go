package ai

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/budget"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

type emptyProviderRepo struct{ database.AIProviderRepository }

func (emptyProviderRepo) List(context.Context) ([]*database.AIProvider, error) { return nil, nil }

// B1：配置类错误要能被上层按类型识别（而不是靠匹配中文文案），网关据此给前端稳定的错误码
func TestLoadAIConfigForRole_UnassignedIsTyped(t *testing.T) {
	s := &aiServiceImpl{providerRepo: emptyProviderRepo{}}
	_, err := s.loadAIConfigForRole(context.Background(), RoleBackground)
	if !errors.Is(err, ErrRoleNotAssigned) {
		t.Errorf("err = %v，应可 errors.Is(ErrRoleNotAssigned)", err)
	}
	wrapped := errors.Join(errors.New("LLM 调用失败"), err)
	if !errors.Is(wrapped, ErrRoleNotAssigned) {
		t.Error("层层包装后仍应可识别")
	}
}

// C：错误码在 ai 包统一分类，网关响应与深度分析状态共用一份
func TestErrorCode(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{fmt.Errorf("x: %w", ErrRoleNotAssigned), "ai_role_unassigned"},
		{fmt.Errorf("x: %w", ErrBudgetExhausted), "ai_budget_exhausted"},
		{fmt.Errorf("第 3 轮: %w", context.DeadlineExceeded), "ai_timeout"},
		{errors.New("AccessDeniedException"), "ai_upstream"}, // 只看类型与状态码，文字不算
		{fmt.Errorf("x: %w", &llm.HTTPError{StatusCode: 401}), "ai_auth"},
		{&llm.HTTPError{StatusCode: 403}, "ai_auth"},
		{&llm.HTTPError{StatusCode: 429}, "ai_rate_limited"},
		{&llm.HTTPError{StatusCode: 504}, "ai_timeout"},
		{&llm.HTTPError{StatusCode: 500}, "ai_upstream"},
		{fmt.Errorf("第 4 轮: %w", &llm.HTTPError{StatusCode: 400}), "ai_bad_request"}, // 请求本身不对：不是密钥问题
		{&llm.KindError{Kind: llm.ErrKindRefused}, "ai_refused"},
		{fmt.Errorf("x: %w", llm.ErrStreamIncomplete), "ai_interrupted"},
		{&llm.KindError{Kind: llm.ErrKindConnectionLost}, "ai_interrupted"},
		{&llm.KindError{Kind: llm.ErrKindUnreachable}, "ai_unreachable"},
		{fmt.Errorf("x: %w", &CooldownError{Remaining: 30 * time.Second}), "ai_cooldown"},            // 后台分析自己的节流，不是模型出错
		{fmt.Errorf("x: %w: %w", ErrBackgroundBusy, context.DeadlineExceeded), "ai_background_busy"}, // 等空位到时限：不算超时
		{nil, ""},
	}
	for _, c := range cases {
		if got := ErrorCode(c.err); got != c.want {
			t.Errorf("ErrorCode(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

// 额度用完：错误码不变，错误分段另带是哪个用途、哪个周期、什么时候恢复
func TestBudgetExhaustedChunk(t *testing.T) {
	resets := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)
	err := fmt.Errorf("角色 chat: %w", &BudgetExhaustedError{BudgetExhaustion: aiops.BudgetExhaustion{Role: "chat", Period: budget.PeriodDaily, ResetsAt: resets}})
	if !errors.Is(err, ErrBudgetExhausted) || ErrorCode(err) != CodeBudgetExhausted {
		t.Fatalf("仍认作额度用完：%v %s", err, ErrorCode(err))
	}
	ch := make(chan *ChatChunk, 1)
	sendErrorFor(ch, configErrorCode(err), err)
	got := <-ch
	if got.Code != CodeBudgetExhausted || got.Budget == nil || got.Budget.Role != "chat" || got.Budget.Period != budget.PeriodDaily || !got.Budget.ResetsAt.Equal(resets) {
		t.Errorf("错误分段：%+v", got)
	}
	ch2 := make(chan *ChatChunk, 1)
	sendErrorFor(ch2, CodeConfig, errors.New("别的"))
	if other := <-ch2; other.Budget != nil {
		t.Errorf("别的失败不带额度：%+v", other)
	}
}

// 后台分析的两种节流：错误码各自的，给模型的说法不写成「调用模型失败」；冷却的错误文字照旧（人点的经对话工具看到它）
func TestThrottleErrors(t *testing.T) {
	cool := &CooldownError{Remaining: 29500 * time.Millisecond}
	if !errors.Is(cool, ErrCooldown) || cool.Error() != "请等待 30 秒后再试" {
		t.Errorf("冷却：%v", cool)
	}
	for _, code := range []string{CodeCooldown, CodeBackgroundBusy} {
		if got := ErrorSummary(code); got == errorSummary(CodeUpstream) || got == "" {
			t.Errorf("%s 的说法：%q", code, got)
		}
	}
}
