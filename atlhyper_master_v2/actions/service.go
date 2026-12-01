package actions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/command"
)

var log = logger.Module("Actions")

const (
	actorSystem    = "atlhyper"
	commandTimeout = 60 * time.Second
	watchTick      = 30 * time.Second
	sourceReport   = "investigation"
)

// 步骤的说明代码
const (
	CodeCriteriaMet    = "criteria_met"
	CodeCriteriaNotMet = "criteria_not_met"
	CodeCommandFailed  = "command_failed"
	CodeResumed        = "resumed" // Master 重启后接着观察
)

// PlanService Planner 的实现
type PlanService struct {
	repo  database.ActionPlanRepository
	cmds  CommandRunner
	snaps SnapshotReader
	now   func() time.Time

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewPlanService 创建方案服务；Start 之后才执行与观察
func NewPlanService(repo database.ActionPlanRepository, cmds CommandRunner, snaps SnapshotReader) *PlanService {
	ctx, cancel := context.WithCancel(context.Background())
	return &PlanService{repo: repo, cmds: cmds, snaps: snaps, now: time.Now, ctx: ctx, cancel: cancel}
}

// Start 接着处理重启前没做完的方案，并开始观察循环
func (s *PlanService) Start() {
	s.resume()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		t := time.NewTicker(watchTick)
		defer t.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-t.C:
				s.tick()
			}
		}
	}()
}

// Stop 停止观察，等进行中的执行结束
func (s *PlanService) Stop() {
	s.cancel()
	s.wg.Wait()
}

// ProposeFromReport 见 Planner
func (s *PlanService) ProposeFromReport(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error {
	for _, p := range proposals {
		if p.Change == nil {
			continue
		}
		if err := p.Change.Validate(); err != nil {
			log.Warn("分析建议里的改动不合格，不建方案", "incident", incidentID, "title", p.Title, "err", err)
			continue
		}
		plan := &model.ActionPlan{ClusterID: clusterID, IncidentID: incidentID, Source: sourceReport, ReportID: reportID,
			Title: p.Title, Rationale: p.Rationale, Change: *p.Change}
		if _, err := s.create(ctx, plan); err != nil {
			return err
		}
	}
	return nil
}

func (s *PlanService) create(ctx context.Context, p *model.ActionPlan) (*model.ActionPlan, error) {
	id, err := newPlanID()
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	p.ID, p.Status, p.Reversible = id, model.PlanProposed, p.Change.Reversible()
	p.Criteria, p.WatchSeconds = defaultCriteria(p.Change), int(defaultWatch.Seconds())
	row, err := toRow(p, now)
	if err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, row, database.ActionPlanStep{At: now, Status: model.PlanProposed, Actor: actorSystem}); err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// Approve 见 Planner：记原值、迁到执行中，指令在后台下发（受服务的 ctx 约束）
func (s *PlanService) Approve(ctx context.Context, id, actor string) (*model.ActionPlan, error) {
	row, plan, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	if plan.Status != model.PlanProposed {
		return nil, model.ErrPlanState
	}
	busy, err := s.repo.CountActive(ctx, row.ClusterID, row.TargetKey, model.PlanInFlight)
	if err != nil {
		return nil, err
	}
	if busy > 0 {
		return nil, model.ErrPlanTargetBusy
	}
	snap, err := s.snaps.GetSnapshot(row.ClusterID)
	if err != nil {
		return nil, fmt.Errorf("读快照: %w", err)
	}
	before := beforeOf(snap, plan.Change)
	now := s.now().UTC()
	row.Status, row.ApprovedBy, row.ApprovedAt, row.UpdatedAt = model.PlanExecuting, actor, now, now
	row.Reversible = before != nil
	if before != nil {
		b, err := json.Marshal(before)
		if err != nil {
			return nil, err
		}
		row.BeforeJSON = string(b)
	}
	ok, err := s.repo.Transition(ctx, row, model.PlanProposed, database.ActionPlanStep{At: now, Status: model.PlanExecuting, Actor: actor})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, model.ErrPlanState
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.execute(id, plan.Change)
	}()
	return s.Get(ctx, id)
}

// execute 下发改动；成功进观察，失败记下
func (s *PlanService) execute(id string, c model.PlanChange) {
	cmdID, err := s.run(s.ctx, id, c)
	next, code := model.PlanWatching, ""
	if err != nil {
		log.Warn("方案执行失败", "plan", id, "err", err)
		next, code = model.PlanFailed, CodeCommandFailed
	}
	s.transition(id, model.PlanExecuting, next, actorSystem, cmdID, code)
}

// run 把改动变成指令下发并等结果
func (s *PlanService) run(ctx context.Context, id string, c model.PlanChange) (string, error) {
	row, err := s.repo.Get(ctx, id)
	if err != nil || row == nil {
		return "", fmt.Errorf("读方案 %s: %v", id, err)
	}
	action, params, err := c.Command()
	if err != nil {
		return "", err
	}
	req := &model.CreateCommandRequest{ClusterID: row.ClusterID, Action: action, Source: command.SourceWeb,
		TargetKind: c.Target.Kind, TargetNamespace: c.Target.Namespace, TargetName: c.Target.Name}
	if params != nil {
		req.Params = params.ToParams()
	}
	res, err := s.cmds.ExecuteCommandSync(ctx, req, commandTimeout)
	if err != nil {
		return "", err
	}
	if !res.Success {
		return res.CommandID, fmt.Errorf("Agent 执行失败: %s", res.Error)
	}
	return res.CommandID, nil
}

// transition 状态 from → to 并追加一步；状态已经被别人改过时什么都不做
func (s *PlanService) transition(id, from, to, actor, cmdID, code string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), 10*time.Second)
	defer cancel()
	row, err := s.repo.Get(ctx, id)
	if err != nil || row == nil {
		log.Error("读方案失败", "plan", id, "err", err)
		return
	}
	now := s.now().UTC()
	row.Status, row.UpdatedAt = to, now
	if _, err := s.repo.Transition(ctx, row, from, database.ActionPlanStep{At: now, Status: to, Actor: actor, CommandID: cmdID, Code: code}); err != nil {
		log.Error("改方案状态失败", "plan", id, "to", to, "err", err)
	}
}

// Keep 见 Planner
func (s *PlanService) Keep(ctx context.Context, id, actor string) (*model.ActionPlan, error) {
	row, plan, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	if plan.Status != model.PlanProposed {
		return nil, model.ErrPlanState
	}
	now := s.now().UTC()
	row.Status, row.UpdatedAt = model.PlanKept, now
	ok, err := s.repo.Transition(ctx, row, model.PlanProposed, database.ActionPlanStep{At: now, Status: model.PlanKept, Actor: actor})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, model.ErrPlanState
	}
	return s.Get(ctx, id)
}

// Get 见 Planner
func (s *PlanService) Get(ctx context.Context, id string) (*model.ActionPlan, error) {
	_, plan, err := s.load(ctx, id)
	return plan, err
}

// List 见 Planner
func (s *PlanService) List(ctx context.Context, clusterID, incidentID string) ([]*model.ActionPlan, error) {
	rows, err := s.repo.List(ctx, database.ActionPlanQuery{ClusterID: clusterID, IncidentID: incidentID})
	if err != nil {
		return nil, err
	}
	out := make([]*model.ActionPlan, 0, len(rows))
	for _, r := range rows {
		p, err := s.withSteps(ctx, r)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *PlanService) load(ctx context.Context, id string) (*database.ActionPlan, *model.ActionPlan, error) {
	row, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if row == nil {
		return nil, nil, model.ErrPlanNotFound
	}
	p, err := s.withSteps(ctx, row)
	return row, p, err
}

func (s *PlanService) withSteps(ctx context.Context, row *database.ActionPlan) (*model.ActionPlan, error) {
	p, err := fromRow(row)
	if err != nil {
		return nil, err
	}
	steps, err := s.repo.Steps(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	p.Steps = make([]model.PlanStep, len(steps))
	for i, st := range steps {
		p.Steps[i] = model.PlanStep{At: st.At.UTC().Format(time.RFC3339), Status: st.Status, Actor: st.Actor, CommandID: st.CommandID, Code: st.Code}
	}
	return p, nil
}

func newPlanID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成方案编号: %w", err)
	}
	return "plan-" + hex.EncodeToString(b), nil
}
