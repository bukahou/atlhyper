package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// 深度分析的角色名与触发方式（与分析模块读的是同一份预算）
const (
	analysisRole  = "analysis"
	triggerManual = "manual"
	triggerAuto   = "auto"
)

// AutonomySettings 设置 · AI 的「AtlHyper 能做到哪一步」（网关只认它）
type AutonomySettings interface {
	GetAutonomy(ctx context.Context) (*model.AIAutonomy, error)
	SetAutonomy(ctx context.Context, upd model.AutonomyUpdate, actor string) (*model.AIAutonomy, error)
}

// AutonomyService 档位：自动还是手动由深度分析的触发方式管，这里另存「生成方案」「自己执行」「白名单」，档位由两边推出来
type AutonomyService struct {
	repo    database.AIAutonomyRepository
	budgets database.AIRoleBudgetRepository
	limits  model.AutonomyLimits // 不随设置变的几项（轮次、每轮几处、工具超时、谁能提问）
	// protected 一律不自动动手的命名空间（设置页提示白名单里写了也不生效；真正拦在 auto_guard.go）
	protected model.ProtectedNamespaces
	now       func() time.Time
}

// NewAutonomyService 创建档位服务；limits 里的轮次、每轮几处、工具超时、谁能提问由调用方从各自的出处给
func NewAutonomyService(repo database.AIAutonomyRepository, budgets database.AIRoleBudgetRepository, limits model.AutonomyLimits) *AutonomyService {
	limits.MaxTargetsPerRun, limits.WatchMinutes = 1, int(defaultWatch.Minutes())
	limits.ReinvestigateAfterSeconds, limits.AutoInvestigationsPerDay = model.AutoReinvestigateAfterSeconds, model.AutoInvestigationsPerDay
	return &AutonomyService{repo: repo, budgets: budgets, limits: limits, protected: model.ProtectedNamespacesWith(), now: time.Now}
}

// SetOwnNamespace 主控自己所在的 K8s 命名空间（不在集群里跑时为空）。只在装配时调用
func (s *AutonomyService) SetOwnNamespace(namespace string) {
	s.protected = model.ProtectedNamespacesWith(namespace)
}

// GetAutonomy 见 AutonomySettings
func (s *AutonomyService) GetAutonomy(ctx context.Context) (*model.AIAutonomy, error) {
	row, err := s.repo.Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("读档位: %w", err)
	}
	mode, err := s.triggerMode(ctx)
	if err != nil {
		return nil, err
	}
	out := &model.AIAutonomy{TriggerMode: mode, Levels: model.AutonomyLevelViews(), Allowlist: []model.AutonomyRule{}, AllowedChanges: model.AutonomyChanges, AllowedTargets: model.AutonomyTargetsNow(), ProtectedNamespaces: s.protected, Limits: s.limits, UpdatedBy: row.UpdatedBy}
	if err := json.Unmarshal([]byte(row.AllowlistJSON), &out.Allowlist); err != nil {
		return nil, fmt.Errorf("白名单: %w", err)
	}
	if !row.UpdatedAt.IsZero() {
		out.UpdatedAt = row.UpdatedAt.UTC().Format(time.RFC3339)
	}
	switch {
	case !row.ProposePlans:
		out.LevelWhenAuto = model.AutonomyInvestigate
	case !row.AutoExecute:
		out.LevelWhenAuto = model.AutonomyPropose
	default:
		out.LevelWhenAuto = model.AutonomyAct
	}
	out.LevelWhenManual = model.AutonomyWatch
	out.Level = out.LevelWhenAuto
	if mode == triggerManual {
		out.Level = out.LevelWhenManual
	}
	return out, nil
}

// SetAutonomy 见 AutonomySettings：0 档把触发方式写成手动；1 档以上而原来是手动时改成自动（定时保留）
func (s *AutonomyService) SetAutonomy(ctx context.Context, upd model.AutonomyUpdate, actor string) (*model.AIAutonomy, error) {
	if err := upd.Validate(); err != nil {
		return nil, err
	}
	level := *upd.Level
	b, err := s.budgets.Get(ctx, analysisRole)
	if err != nil {
		return nil, fmt.Errorf("读深度分析的设置: %w", err)
	}
	if b == nil {
		return nil, model.ErrAnalysisNotConfigured
	}
	mode := "" // 不用改
	switch {
	case level == model.AutonomyWatch && b.AutoTriggerMode != triggerManual:
		mode = triggerManual
	case level > model.AutonomyWatch && (b.AutoTriggerMode == triggerManual || b.AutoTriggerMode == ""):
		mode = triggerAuto
	}
	if upd.Allowlist == nil {
		upd.Allowlist = []model.AutonomyRule{}
	}
	list, err := json.Marshal(upd.Allowlist)
	if err != nil {
		return nil, err
	}
	err = s.repo.SaveWithTriggerMode(ctx, &database.AIAutonomy{
		ProposePlans: level >= model.AutonomyPropose, AutoExecute: level >= model.AutonomyAct,
		AllowlistJSON: string(list), UpdatedAt: s.now().UTC(), UpdatedBy: actor,
	}, analysisRole, mode)
	switch {
	case errors.Is(err, database.ErrAIRoleBudgetMissing):
		return nil, model.ErrAnalysisNotConfigured // 读完之后被删了
	case err != nil:
		return nil, fmt.Errorf("写档位与深度分析的触发方式: %w", err)
	}
	return s.GetAutonomy(ctx)
}

func (s *AutonomyService) triggerMode(ctx context.Context) (string, error) {
	b, err := s.budgets.Get(ctx, analysisRole)
	if err != nil {
		return "", fmt.Errorf("读深度分析的设置: %w", err)
	}
	if b == nil || b.AutoTriggerMode == "" {
		return triggerAuto, nil // 与后台触发的缺省一致
	}
	return b.AutoTriggerMode, nil
}

// AutoModelCallsAllowed 现在这一档 AtlHyper 能不能自己调模型（model.HandlingAt）：自动摘要、自动调查、组员加入后的重查、
// 自动起草复盘都在调模型之前问它；读不到档位时返回错误（调用方按不能处理）
func (s *AutonomyService) AutoModelCallsAllowed(ctx context.Context) (bool, error) {
	a, err := s.GetAutonomy(ctx)
	if err != nil {
		return false, err
	}
	return model.HandlingAt(a.Level).AutoModelCalls, nil
}

// PlanPolicy 见 PolicySource：档位由触发方式与存储的两个开关推出
func (s *AutonomyService) PlanPolicy(ctx context.Context) (PlanPolicy, error) {
	a, err := s.GetAutonomy(ctx)
	if err != nil {
		return PlanPolicy{}, err
	}
	h := model.HandlingAt(a.Level)
	return PlanPolicy{Propose: h.Propose, AutoExecute: h.AutoExecute, Allowlist: a.Allowlist,
		MaxAutoPerReport: a.Limits.MaxTargetsPerRun}, nil
}

var (
	_ PolicySource     = (*AutonomyService)(nil)
	_ AutonomySettings = (*AutonomyService)(nil)
)
