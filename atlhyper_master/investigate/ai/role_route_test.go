package ai

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/budget"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// routeProviderRepo 主提供商（ID 1，持有后台分析）与备用提供商（ID 2，不持有用途）；别的 ID 查不到（如已删除）
type routeProviderRepo struct {
	database.AIProviderRepository
}

var (
	routePrimary  = &database.AIProvider{ID: 1, Name: "主", Provider: "openai", Model: "primary-model", Roles: []string{RoleBackground}}
	routeFallback = &database.AIProvider{ID: 2, Name: "备用", Provider: "openai", Model: "fallback-model"}
)

func (routeProviderRepo) List(context.Context) ([]*database.AIProvider, error) {
	return []*database.AIProvider{routePrimary, routeFallback}, nil
}

func (routeProviderRepo) GetByID(_ context.Context, id int64) (*database.AIProvider, error) {
	switch id {
	case routePrimary.ID:
		return routePrimary, nil
	case routeFallback.ID:
		return routeFallback, nil
	}
	return nil, nil
}

func (routeProviderRepo) IncrementUsage(context.Context, int64, int64, int64, float64) error {
	return nil
}
func (routeProviderRepo) UpdateStatus(context.Context, int64, string, string) error { return nil }

// routeBudgetRepo 固定的一份预算（当前周期内，不跨日清零）；nil = 没有预算记录
type routeBudgetRepo struct {
	database.AIRoleBudgetRepository
	budget *database.AIRoleBudget
}

func (r *routeBudgetRepo) Get(context.Context, string) (*database.AIRoleBudget, error) {
	if r.budget == nil {
		return nil, nil
	}
	copied := *r.budget
	return &copied, nil
}

func (r *routeBudgetRepo) IncrementUsage(context.Context, string, database.AIBudgetUsage) error {
	return nil
}

// 这个用途现在调用用哪个提供商：RouteRole（自动调查调用前问的）与真调用（Complete，人点的调查同样经它）是同一处判断——
// 主额度还有用主的；用完、备用可用用备用；用完、备用不可用（没配或已删除）为额度用完，两边给的 Exhaustion 相同；没分配两边都是 ErrRoleNotAssigned
func TestRouteRole_SameDecisionAsCall(t *testing.T) {
	now := time.Now().UTC()
	fallbackID, goneID := routeFallback.ID, int64(99)
	exhausted := func(fallback *int64) *database.AIRoleBudget {
		return &database.AIRoleBudget{Role: RoleBackground, DailyCallLimit: 3, DailyCallsUsed: 3, DailyResetAt: &now, MonthlyResetAt: &now, FallbackProviderID: fallback}
	}
	cases := []struct {
		name         string
		role         string
		budget       *database.AIRoleBudget
		wantProvider string // 空 = 不能调用
		wantFallback bool
		wantErr      error
	}{
		{"没有预算记录", RoleBackground, nil, "主", false, nil},
		{"主额度还有", RoleBackground, &database.AIRoleBudget{Role: RoleBackground, DailyCallLimit: 3, DailyCallsUsed: 2, DailyResetAt: &now, MonthlyResetAt: &now, FallbackProviderID: &fallbackID}, "主", false, nil},
		{"主额度用完、备用可用", RoleBackground, exhausted(&fallbackID), "备用", true, nil},
		{"主额度用完、没配备用", RoleBackground, exhausted(nil), "", false, ErrBudgetExhausted},
		{"主额度用完、备用已删除", RoleBackground, exhausted(&goneID), "", false, ErrBudgetExhausted},
		{"用途没分配", RoleAnalysis, nil, "", false, ErrRoleNotAssigned},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			budgets := &routeBudgetRepo{budget: c.budget}
			var builtFor []string
			s := &aiServiceImpl{providerRepo: routeProviderRepo{}, budgetRepo: budgets, budgets: budget.NewLedger(budgets),
				newClient: func(cfg llm.Config) (llm.LLMClient, error) {
					builtFor = append(builtFor, cfg.Model)
					return &scriptedLLM{rounds: [][]*llm.Chunk{{text("{}"), done(1, 1)}}}, nil
				}}
			ctx := context.Background()

			route, routeErr := s.RouteRole(ctx, c.role)
			res, callErr := s.Complete(ctx, &CompleteRequest{Role: c.role, SystemPrompt: "s", UserPrompt: "u"})

			if c.wantErr != nil {
				if !errors.Is(routeErr, c.wantErr) || !errors.Is(callErr, c.wantErr) {
					t.Fatalf("两边都应是 %v：RouteRole %v，Complete %v", c.wantErr, routeErr, callErr)
				}
				var a, b *BudgetExhaustedError
				if errors.As(routeErr, &a) != errors.As(callErr, &b) || (a != nil && a.BudgetExhaustion != b.BudgetExhaustion) {
					t.Errorf("额度用完的说明两边应相同：%+v / %+v", a, b)
				}
				if len(builtFor) != 0 {
					t.Errorf("不能调用时不建客户端：%v", builtFor)
				}
				return
			}
			if routeErr != nil || callErr != nil {
				t.Fatalf("应能调用：RouteRole %v，Complete %v", routeErr, callErr)
			}
			if route.ProviderName != c.wantProvider || route.Fallback != c.wantFallback {
				t.Errorf("RouteRole = %+v，应为 %s（备用 %v）", route, c.wantProvider, c.wantFallback)
			}
			if res.ProviderName != route.ProviderName || res.ProviderID != route.ProviderID {
				t.Errorf("真调用用的是 %s(%d)，RouteRole 说的是 %s(%d)", res.ProviderName, res.ProviderID, route.ProviderName, route.ProviderID)
			}
			wantModel := routePrimary.Model
			if c.wantFallback {
				wantModel = routeFallback.Model
			}
			if len(builtFor) != 1 || builtFor[0] != wantModel {
				t.Errorf("客户端按 %v 建，应为 %s", builtFor, wantModel)
			}
		})
	}
}

// brokenFallbackRepo 主提供商读得出，按编号读备用提供商时库出错
type brokenFallbackRepo struct {
	routeProviderRepo
	err error
}

func (r brokenFallbackRepo) GetByID(context.Context, int64) (*database.AIProvider, error) {
	return nil, r.err
}

// 额度用完、备用提供商读不出：说读失败，不说成额度用完（那会让人去加额度，也会记进「因额度没查」）
func TestRouteRole_FallbackUnreadableIsNotExhausted(t *testing.T) {
	now, fallbackID, broken := time.Now().UTC(), routeFallback.ID, errors.New("disk I/O error")
	budgets := &routeBudgetRepo{budget: &database.AIRoleBudget{Role: RoleBackground, DailyCallLimit: 3, DailyCallsUsed: 3,
		DailyResetAt: &now, MonthlyResetAt: &now, FallbackProviderID: &fallbackID}}
	s := &aiServiceImpl{providerRepo: brokenFallbackRepo{err: broken}, budgetRepo: budgets, budgets: budget.NewLedger(budgets)}
	if _, err := s.RouteRole(context.Background(), RoleBackground); !errors.Is(err, broken) || errors.Is(err, ErrBudgetExhausted) {
		t.Errorf("应是读失败、不是额度用完：%v", err)
	}
}
