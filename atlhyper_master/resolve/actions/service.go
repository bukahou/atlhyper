package actions

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("Actions")

const (
	actorSystem    = model.PlanActorSystem
	commandTimeout = 60 * time.Second
	watchTick      = 30 * time.Second
)

// PlanService Planner 的实现
type PlanService struct {
	repo      database.ActionPlanRepository
	cmds      CommandRunner
	snaps     SnapshotReader
	incidents IncidentReader
	policy    PolicySource
	audit     AuditWriter
	now       func() time.Time

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// running 本进程正在后台下发的方案（观察循环不碰它们）
	running   map[string]bool
	runningMu sync.Mutex
	// pendingResults 已经拿到执行结果、写库出错还没写进去的方案（runningMu 保护）：观察循环每轮先补写，期间不碰这些方案、不重新执行。
	// 只在本进程内存里，主控重启后没有了（重启后接手见 adopt）
	pendingResults map[string]pendingResult

	// listeners 方案在等人批准、有了结果、3 档自己执行时通知谁（通知模块）；只在装配时登记
	listeners []aiops.ActivityListener

	// src 按事件推成功条件、期满时判服务指标要的数；只在装配时设
	src CriteriaSources

	// timeline 方案的几步记进事件时间线；没接上时不记。只在装配时设
	timeline IncidentTimeline
	// routing 调查给的方案挂哪起事件、新结论作废哪些；只在装配时设
	routing IncidentRouting
	// guard 只拦自动执行的几道核对要的数；没接上时一律不自动执行。只在装配时设
	guard AutoGuard
	// profiles 抓剖析的方案用的剖析服务；只在装配时设
	profiles ProfileCapturer
	// records 指令历史；没接上时不按它核对（当作查不到）。只在装配时设
	records CommandRecords
}

// SetCommandRecords 接上指令历史。只在装配时调用（Start 之前）
func (s *PlanService) SetCommandRecords(r CommandRecords) { s.records = r }

// SetIncidentRouting 接上「方案按改动的对象挂到它自己的事件」要的两样。只在装配时调用（Start 之前）
func (s *PlanService) SetIncidentRouting(r IncidentRouting) { s.routing = r }

// SetIncidentTimeline 接上事件时间线：挂在事件上的方案，批准、执行完成与结果各记一条。只在装配时调用（Start 之前）
func (s *PlanService) SetIncidentTimeline(w IncidentTimeline) { s.timeline = w }

// SetCriteriaSources 接上按事件推成功条件、判服务指标要的数。只在装配时调用（Start 之前）
func (s *PlanService) SetCriteriaSources(src CriteriaSources) { s.src = src }

// SubscribeActivity 登记一个监听者。只在装配时调用（Start 之前）
func (s *PlanService) SubscribeActivity(fn aiops.ActivityListener) {
	s.listeners = append(s.listeners, fn)
}

// outcomeActivity 方案的哪几种结果要通知
var outcomeActivity = map[string]aiops.ActivityKind{
	model.PlanSucceeded:      aiops.ActivityPlanSucceeded,
	model.PlanFailed:         aiops.ActivityPlanFailed,
	model.PlanRolledBack:     aiops.ActivityPlanRolledBack,
	model.PlanRollbackFailed: aiops.ActivityPlanRollbackFailed,
}

// publish 把方案的这一步交给各监听者。不挂在事件上的方案没有可通知的对象，不发
func (s *PlanService) publish(kind aiops.ActivityKind, incidentID, actor string, plan aiops.PlanActivity) {
	if incidentID == "" {
		return
	}
	s.tell(aiops.IncidentActivity{Kind: kind, IncidentID: incidentID, At: s.now().UTC(), Actor: actor, Plan: &plan})
}

func (s *PlanService) tell(activity aiops.IncidentActivity) {
	for _, fn := range s.listeners {
		fn(activity)
	}
}

// NewPlanService 创建方案服务；Start 之后才执行与观察。incidents 判方案挂的事件关没关（关了的待批准方案作废），
// policy 决定建不建方案、哪些不等批准，audit 记自己执行的那几次
func NewPlanService(repo database.ActionPlanRepository, cmds CommandRunner, snaps SnapshotReader, incidents IncidentReader, policy PolicySource, audit AuditWriter) *PlanService {
	ctx, cancel := context.WithCancel(context.Background())
	return &PlanService{repo: repo, cmds: cmds, snaps: snaps, incidents: incidents, policy: policy, audit: audit, now: time.Now, ctx: ctx, cancel: cancel}
}

// Start 开始观察循环（重启前没做完的方案由循环按现值接上）
func (s *PlanService) Start() {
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

// PurgeDetachedBefore 删不挂在事件上（容量页、手动建的）、在 before 之前就结束了的方案，连同步骤。
// 挂在事件上的随事件的保留期删；还没结束的（待批准、执行、观察、改回去中）不删
func (s *PlanService) PurgeDetachedBefore(ctx context.Context, before time.Time) (int64, error) {
	return s.repo.DeleteDetachedBefore(ctx, before, model.PlanOpenStatuses)
}
