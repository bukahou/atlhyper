package actions

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/mq"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"

	"github.com/google/uuid"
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

	// listeners 方案有了结果、3 档自己执行时通知谁（通知模块）；只在装配时登记
	listeners []aiops.ActivityListener

	// src 按事件推成功条件、期满时判服务指标要的数；只在装配时设
	src CriteriaSources

	// timeline 方案的几步记进事件时间线；没接上时不记。只在装配时设
	timeline IncidentTimeline
	// routing 调查给的方案挂哪起事件、新结论作废哪些；只在装配时设
	routing IncidentRouting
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
	activity := aiops.IncidentActivity{Kind: kind, IncidentID: incidentID, At: s.now().UTC(), Actor: actor, Plan: &plan}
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

// ProposeFromReport 见 Planner
func (s *PlanService) ProposeFromReport(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error {
	return s.proposeAll(ctx, clusterID, incidentID, reportID, proposals, true)
}

// ProposeForApproval 见 Planner
func (s *PlanService) ProposeForApproval(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error {
	return s.proposeAll(ctx, clusterID, incidentID, reportID, proposals, false)
}

// proposeAll 逐条建方案；mayExecute 为假时白名单里的也只留在待批准
func (s *PlanService) proposeAll(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal, mayExecute bool) error {
	policy, err := s.policy.PlanPolicy(ctx)
	if err != nil {
		return fmt.Errorf("读档位: %w", err)
	}
	if !policy.Propose {
		return nil // 1 档：只调查，建议留在报告里
	}
	auto := 0 // 这份报告已经自己执行了几条
	for _, p := range proposals {
		if p.Change == nil {
			continue
		}
		if !slices.Contains(model.ReportChangeKinds, p.Change.Kind) {
			log.Warn("分析建议里的改动类型调查不能提，不建方案", "incident", incidentID, "kind", p.Change.Kind)
			continue
		}
		if err := p.Change.Validate(); err != nil {
			log.Warn("分析建议里的改动不合格，不建方案", "incident", incidentID, "title", p.Title, "err", err)
			continue
		}
		plan := &model.ActionPlan{ClusterID: clusterID, IncidentID: s.incidentOf(ctx, clusterID, p.Change.EntityKey(), incidentID),
			Source: model.PlanSourceInvestigation, ReportID: reportID,
			Title: p.Title, Rationale: p.Rationale, Change: *p.Change}
		created, err := s.create(ctx, plan)
		if err != nil {
			// 只跳过这一条（如回到上一次的镜像定不出镜像），同一份报告里别的建议照建
			log.Warn("分析建议没能建成方案，跳过这一条", "incident", incidentID, "title", p.Title, "kind", p.Change.Kind, "target", p.Change.EntityKey(), "err", err)
			continue
		}
		// 调副本数而对象归 HPA 管：执行了也会被改回，白名单里的也不自动执行（不占这份报告的名额）；
		// 自动执行要的几项没齐、没执行的同样不占名额。
		// 白名单里的没有自动执行，一律把原因记进事件时间线（不发通知）
		switch {
		case !policy.AutoApproves(created.Change):
		case !mayExecute:
			s.recordAutoHeld(ctx, created, s.now().UTC(), model.PlanHeldBeforeRecovery, nil)
		case created.HPA != nil:
			s.recordAutoHeld(ctx, created, s.now().UTC(), model.PlanHeldHPAManaged, nil)
		case auto >= policy.MaxAutoPerReport:
			s.recordAutoHeld(ctx, created, s.now().UTC(), model.PlanHeldQuotaUsed, nil)
		default:
			if held := s.autoApprove(ctx, created); !held {
				auto++
			}
		}
	}
	return nil
}

// incidentOf 方案挂哪起事件：改动的对象自己有没关闭的事件（主体就是它；进行中或恢复观察中）时挂那起，有几起取最近开始的（计划内的中断不挂）；
// 没有、或查不到时挂调查所在的那起
func (s *PlanService) incidentOf(ctx context.Context, clusterID, objectKey, investigated string) string {
	if s.routing.Entities == nil {
		return investigated
	}
	rows, err := s.routing.Entities.ListByEntity(ctx, clusterID, []string{objectKey}, time.Time{})
	if err != nil {
		log.Warn("查改动对象自己的事件失败，方案挂在调查所在的事件", "incident", investigated, "object", objectKey, "err", err)
		return investigated
	}
	for _, inc := range rows {
		if inc.Subject == objectKey && !incidentClosed(inc) && !inc.IsExpected() {
			return inc.ID
		}
	}
	return investigated
}

// ProposeChange 按给定的改动建一个待批准的方案（容量页等不来自事件分析的入口）。
// 同一对象上已经有同一来源、还没结束的方案（待批准或执行、观察、改回去中）时返回它，不重复建
func (s *PlanService) ProposeChange(ctx context.Context, clusterID, source string, change model.PlanChange, actor string) (*model.ActionPlan, error) {
	if err := change.Validate(); err != nil {
		return nil, fmt.Errorf("%w：%v", model.ErrPlanInvalid, err)
	}
	open, err := s.repo.List(ctx, database.ActionPlanQuery{ClusterID: clusterID, Source: source, TargetKey: change.EntityKey(), Statuses: model.PlanOpenStatuses})
	if err != nil {
		return nil, err
	}
	for _, r := range open {
		code, err := s.replaceableCode(ctx, r)
		if err != nil {
			return nil, err
		}
		if code == "" {
			return s.Get(ctx, r.ID)
		}
		if err := s.expire(ctx, r, code); err != nil { // 现在标，另建一个
			return nil, err
		}
	}
	return s.createBy(ctx, &model.ActionPlan{ClusterID: clusterID, Source: source, Change: change}, actor, true)
}

// proposedTargetReplaced 待批准的方案改的对象在最新快照里已删掉重建（与批准时同一个核对，见 identity.go）。
// 读不到快照、方案读不出、对象这一轮不在快照里时判不了，为 false（照旧返回那一份）
func (s *PlanService) proposedTargetReplaced(r *database.ActionPlan) bool {
	snap, err := s.snaps.GetSnapshot(r.ClusterID)
	if err != nil || snap == nil {
		return false
	}
	p, err := fromRow(r)
	if err != nil {
		return false
	}
	return targetReplaced(p, snap)
}

// resolveRollback 回到上一次的镜像：建方案时从快照里的版本历史定下镜像（之后执行、改回去都按这个镜像）
func (s *PlanService) resolveRollback(p *model.ActionPlan) error {
	snap, err := s.snaps.GetSnapshot(p.ClusterID)
	if err != nil {
		return fmt.Errorf("读快照: %w", err)
	}
	img, err := previousImage(snap, p.Change.Target.Namespace, p.Change.Target.Name, p.Change.Container)
	if err != nil {
		return fmt.Errorf("%w：%v", model.ErrPlanInvalid, err)
	}
	if err := (command.UpdateImageParams{Container: p.Change.Container, Image: img}).Validate(); err != nil {
		return fmt.Errorf("%w：历史里的镜像 %q 不合格：%v", model.ErrPlanInvalid, img, err)
	}
	p.Change.Image = img
	return nil
}

func (s *PlanService) create(ctx context.Context, p *model.ActionPlan) (*model.ActionPlan, error) {
	return s.createBy(ctx, p, actorSystem, false)
}

// createBy 建方案，第一步「已生成」记在 actor 名下。once：写入的那一刻同一来源、同一对象已有没结束的方案（别人抢先提了）时用那一份，不另建
func (s *PlanService) createBy(ctx context.Context, p *model.ActionPlan, actor string, once bool) (*model.ActionPlan, error) {
	id, err := newPlanID()
	if err != nil {
		return nil, err
	}
	if p.Change.Kind == model.ChangeRollbackImage {
		if err := s.resolveRollback(p); err != nil {
			return nil, err
		}
	}
	now := s.now().UTC()
	p.ID, p.Status, p.Reversible = id, model.PlanProposed, p.Change.Reversible()
	if p.Change.IsReadOnly() { // 抓剖析：没有成功条件、不观察
		p.Criteria, p.WatchSeconds, p.WatchFrom = []model.PlanCriterion{}, 0, model.WatchFromExecuted
	} else {
		snap, err := s.snaps.GetSnapshot(p.ClusterID)
		if err != nil {
			snap = nil // 读不到快照：能不能改回按类型、条件只按事件信号推，批准时再按原值定
		}
		if snap != nil {
			p.Reversible, _ = reversibility(snap, p.Change) // 按对象现在的值
			rememberTarget(p, snap)
		}
		if p.Source == model.PlanSourceInvestigation {
			if evidence, ok := s.evidenceOf(ctx, p.ReportID, snap, p.Change); ok {
				p.Evidence = evidence
			}
		}
		if p.Criteria, p.CriteriaNote, err = s.criteriaFor(ctx, p, snap); err != nil {
			return nil, err
		}
		p.WatchSeconds, p.WatchFrom = int(defaultWatch.Seconds()), model.WatchFromOf(p.Criteria)
	}
	row, err := toRow(p, now)
	if err != nil {
		return nil, err
	}
	first := database.ActionPlanStep{At: now, Status: model.PlanProposed, Actor: actor}
	if !once {
		if err := s.repo.Create(ctx, row, first); err != nil {
			return nil, err
		}
		return s.Get(ctx, id)
	}
	existing, err := s.repo.CreateUnlessOpen(ctx, row, first, model.PlanOpenStatuses)
	if err != nil {
		return nil, err
	}
	if existing != "" {
		return s.Get(ctx, existing)
	}
	return s.Get(ctx, id)
}

// Approve 见 Planner：记原值、迁到执行中（这一步带上指令编号）、同步入队，结果在后台等（受服务的 ctx 约束）。
// 入队失败（集群不在线等）当场记失败、什么都没改；记失败也写不进库时返回 ErrPlanResultPending（方案在库里还是执行中，之后补记）。
// 返回的方案里「执行中」那一步的指令编号供网关记进审计
func (s *PlanService) Approve(ctx context.Context, id string, actor model.PlanActor) (*model.ActionPlan, error) {
	return s.approve(ctx, id, actor, false)
}

// approve 人批准（auto = false）与 3 档自动执行（auto = true）共用：批准前算一次缺哪几项（gapsOf）并随「执行中」一起记下；
// 自动执行另核对授权，缺任何一项时返回 autoHeldError（什么都不改）
func (s *PlanService) approve(ctx context.Context, id string, actor model.PlanActor, auto bool) (*model.ActionPlan, error) {
	row, plan, err := s.load(ctx, id)
	if err != nil {
		return nil, err
	}
	if plan.Status != model.PlanProposed {
		return nil, model.ErrPlanState
	}
	code, err := s.expiryCode(ctx, row)
	if err != nil {
		return nil, err
	}
	if code != "" {
		if err := s.expire(ctx, row, code); err != nil {
			return nil, err
		}
		return nil, model.ErrPlanExpired
	}
	busy, err := s.repo.CountActive(ctx, row.ClusterID, row.TargetKey, model.PlanInFlight)
	if err != nil {
		return nil, err
	}
	if busy > 0 {
		return nil, model.ErrPlanTargetBusy
	}
	var snap *cluster.ClusterSnapshot
	var snapErr error
	if !plan.Change.IsReadOnly() {
		snap, snapErr = s.snaps.GetSnapshot(row.ClusterID)
	}
	// 先记下核对时事件的样子，再核对缺哪几项：写入批准的那一条同时要求事件仍是这个样子（见 approvalGuard）
	guard, closed, err := s.approvalGuard(ctx, plan, auto)
	if err != nil {
		return nil, err
	}
	if closed {
		if err := s.expire(ctx, row, model.PlanCodeIncidentClosed); err != nil {
			return nil, err
		}
		return nil, model.ErrPlanExpired
	}
	gaps := s.gapsOf(ctx, plan, snap, snapErr)
	if auto {
		if gaps = append(gaps, s.authorizedGap(ctx, plan.Change)...); len(gaps) > 0 {
			return nil, &autoHeldError{gaps: gaps}
		}
	}
	row.ApprovalGapsJSON = gapsJSON(gaps)
	if plan.Change.IsReadOnly() {
		return heldIfIncidentMoved(auto)(s.startApproved(ctx, row, plan, actor, guard, nil, nil)) // 抓剖析：只读，不记原值
	}
	if snapErr != nil {
		return nil, fmt.Errorf("读快照: %w", snapErr)
	}
	// 与交报告时同一套核对：对象或容器不在时不执行；没有快照、这一类这一轮没采到时核对不了，照旧执行
	switch check := TargetInSnapshot(snap, plan.Change); {
	case check.Missing():
		return nil, model.ErrPlanTargetMissing
	case check.Skipped != "":
		log.Info("批准时没核对改动的对象与容器", "plan", id, "target", row.TargetKey, "reason", check.Skipped)
	}
	// 同名删掉重建了：现在的不是方案当初看的那一个（与接手、观察、改回去同一个核对）；是同一个时按这一刻的快照重记
	if targetReplaced(plan, snap) {
		return nil, model.ErrPlanTargetReplaced
	}
	rememberTarget(plan, snap)
	row.TargetUID, row.TargetCreatedAt = plan.TargetUID, plan.TargetCreatedAt
	// 与重启后接手、改回去同一处托管核对；HPA 一类没采到（判不了）时人批准照常放行，缺项已记下（自动执行已在 gaps 里拦下）
	switch takeoverOf(snap, plan.Change) {
	case takeoverArgo:
		return nil, model.ErrPlanArgoManaged
	case takeoverHPA:
		return nil, model.ErrPlanHPAManaged
	}
	return heldIfIncidentMoved(auto)(s.startApproved(ctx, row, plan, actor, guard, beforeOf(snap, plan.Change), snap))
}

// startApproved 迁到执行中（这一步带上指令编号）并开始执行：改动的指令同步入队、结果在后台等；抓剖析在后台抓。
// 执行权（markRunning）在「执行中」写进库之前占住：观察循环一看到「执行中」，本进程已登记在处理，不会当成重启前留下的去接手。
// 当场结束的路径在返回前放掉执行权；交给后台的（等结果、抓剖析）由后台做完时放掉
// guard 是写入批准时要同时成立的条件；snap 是批准时核对用的那份快照（下发的指令按它填期望的对象；只读的抓剖析为 nil）
func (s *PlanService) startApproved(ctx context.Context, row *database.ActionPlan, plan *model.ActionPlan, actor model.PlanActor, guard database.ActionPlanGuard, before *model.PlanChange, snap *cluster.ClusterSnapshot) (*model.ActionPlan, error) {
	id := row.ID
	now := s.now().UTC()
	proposed := *row // 来源的调查被取代时按批准前的样子作废（不留批准人、原值）
	proposed.ApprovalGapsJSON = ""
	row.Status, row.ApprovedBy, row.ApprovedAt, row.UpdatedAt = model.PlanExecuting, actor.Name, now, now
	row.Reversible = before != nil
	if before != nil {
		b, err := json.Marshal(before)
		if err != nil {
			return nil, err
		}
		row.BeforeJSON = string(b)
	}
	if !s.markRunning(id) {
		return nil, model.ErrPlanState // 同一方案的另一次批准正在处理
	}
	handedOff := false
	defer func() {
		if !handedOff {
			s.unmarkRunning(id)
		}
	}()
	cmdID := uuid.NewString()
	ok, err := s.repo.TransitionGuarded(ctx, row, model.PlanProposed, database.ActionPlanStep{At: now, Status: model.PlanExecuting, Actor: actor.Name, CommandID: cmdID}, guard)
	if errors.Is(err, database.ErrActionPlanReportSuperseded) {
		if err := s.expire(context.WithoutCancel(ctx), &proposed, model.PlanCodeSuperseded); err != nil {
			return nil, fmt.Errorf("标方案被取代: %w", err)
		}
		log.Info("批准时方案来源的调查已被取代，方案作废", "plan", id, "report", row.ReportID)
		return nil, model.ErrPlanSuperseded
	}
	if errors.Is(err, database.ErrActionPlanIncidentChanged) {
		return nil, s.incidentMoved(context.WithoutCancel(ctx), &proposed)
	}
	if errors.Is(err, database.ErrActionPlanPreviousUnverified) { // 只有自动执行带这一条
		return nil, &autoHeldError{gaps: []model.PlanNeedGap{{Need: model.PlanNeedPreviousVerified}}}
	}
	if errors.Is(err, database.ErrActionPlanTargetBusy) {
		return nil, model.ErrPlanTargetBusy // 与批准前的计数之间被别人抢先批准了同一对象
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, model.ErrPlanState
	}
	s.recordTimeline(context.WithoutCancel(ctx), row, now, model.PlanExecuting, actor.Name, "")
	plan.ApprovedBy = actor.Name
	if plan.Change.IsReadOnly() {
		s.launchCapture(plan, cmdID, actor.UserID)
		handedOff = true
		return s.Get(ctx, id)
	}
	if err := s.issue(context.WithoutCancel(ctx), refFor(plan, snap), plan.Change, cmdID, actor.UserID); err != nil {
		log.Warn("方案的指令没能下发", "plan", id, "err", err)
		if errors.Is(s.settleStep(id, model.PlanExecuting, model.PlanFailed, cmdID, model.PlanCodeNotIssued), errResultPending) {
			// 方案在库里还是执行中：不能当成批准成功返回（页面与审计会以为下发了）
			return nil, fmt.Errorf("%w: %w", model.ErrPlanResultPending, err)
		}
		return s.Get(ctx, id)
	}
	s.await(id, cmdID)
	handedOff = true
	return s.Get(ctx, id)
}

// planRef 下发指令时要的方案信息：哪个集群、哪个方案、谁批准的；expect 指令期望改的对象（见 expectOf）
type planRef struct {
	clusterID, id, approvedBy string
	expect                    *command.TargetExpect
}

// refFor 按下发前核对用的那份快照定下指令期望的对象
func refFor(p *model.ActionPlan, snap *cluster.ClusterSnapshot) planRef {
	return planRef{clusterID: p.ClusterID, id: p.ID, approvedBy: p.ApprovedBy, expect: expectOf(p, snap)}
}

// issue 把改动变成指令入队（不等结果）。指令带上方案编号作下发者说明，人批准的带上这个人。
// 写操作只开放给 web 通道；AtlHyper 自己批准的方案（3 档）在指令历史里记来源 ai，执行、重发、改回去都是
func (s *PlanService) issue(ctx context.Context, plan planRef, c model.PlanChange, cmdID string, userID int64) error {
	action, params, err := c.Command()
	if err != nil {
		return err
	}
	req := &model.CreateCommandRequest{ClusterID: plan.clusterID, Action: action, Source: command.SourceWeb, UserID: userID,
		CommandID: cmdID, Issuer: "plan:" + plan.id, Expect: plan.expect,
		TargetKind: c.Target.Kind, TargetNamespace: c.Target.Namespace, TargetName: c.Target.Name}
	if plan.approvedBy == actorSystem {
		req.HistorySource = command.SourceAI
	}
	if params != nil {
		req.Params = params.ToParams()
	}
	_, err = s.cmds.CreateCommand(ctx, req)
	return err
}

// await 在后台等这条指令的结果并迁状态。调用方已占住执行权（见 startApproved、adopt），由这里等完时放掉；
// 等的期间观察循环不碰这个方案
func (s *PlanService) await(id, cmdID string) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer s.unmarkRunning(id)
		res, err := s.cmds.WaitCommandResult(s.ctx, cmdID, commandTimeout)
		if err == nil {
			err = failedResult(res)
		}
		s.settle(id, cmdID, err)
	}()
}

// markRunning 占住这个方案的执行权（本进程正在处理它）；已被占住时返回 false。
// 批准与观察循环的接手都先占它，占到的才能下发
func (s *PlanService) markRunning(id string) bool {
	s.runningMu.Lock()
	defer s.runningMu.Unlock()
	if s.running == nil {
		s.running = map[string]bool{}
	}
	if _, pending := s.pendingResults[id]; s.running[id] || pending {
		return false
	}
	s.running[id] = true
	return true
}

func (s *PlanService) unmarkRunning(id string) {
	s.runningMu.Lock()
	delete(s.running, id)
	s.runningMu.Unlock()
}

// isRunning 本进程正在处理这个方案，或它有还没写进库的执行结果
func (s *PlanService) isRunning(id string) bool {
	s.runningMu.Lock()
	defer s.runningMu.Unlock()
	_, pending := s.pendingResults[id]
	return s.running[id] || pending
}

// settle 按下发结果迁状态：
// 成功 → 观察；停机打断 → 不动（留在执行中，重启后由观察循环按现值接上）；被撤回 → 不动（撤回那一方已写好）；
// 到时限没被取走（已撤回，什么都没改）→ 失败；取走了结果没回来、或 Agent 没法确认写没写上 → 照常观察；其余 → 失败
func (s *PlanService) settle(id, cmdID string, err error) {
	switch {
	case err == nil:
		s.settleStep(id, model.PlanExecuting, model.PlanWatching, cmdID, "")
		s.noteRecoveredAfterTaken(id)
	case s.ctx.Err() != nil:
		log.Info("停机打断了方案执行，重启后接着处理", "plan", id)
	case errors.Is(err, mq.ErrWithdrawn):
		log.Info("方案的指令在被取走之前撤回了", "plan", id) // 撤回时方案已一并改成已撤回（同一个事务）
	case errors.Is(err, mq.ErrNotDelivered):
		log.Warn("方案的指令没被 Agent 取走，已撤回", "plan", id)
		s.settleStep(id, model.PlanExecuting, model.PlanFailed, cmdID, model.PlanCodeNotDelivered)
	case errors.Is(err, mq.ErrWaitTimeout), errors.Is(err, errWriteUnverified):
		log.Warn("方案的指令已被取走，结果没回来或 Agent 没法确认写没写上，照常观察", "plan", id, "err", err)
		s.settleStep(id, model.PlanExecuting, model.PlanWatching, cmdID, model.PlanCodeResultUnknown)
		s.noteRecoveredAfterTaken(id)
	default:
		log.Warn("方案执行失败", "plan", id, "err", err)
		s.settleStep(id, model.PlanExecuting, model.PlanFailed, cmdID, errPlanCode(err))
	}
}

// relaunch 重启前没做完、上一条指令确定没执行、对象还是原值的方案：用新的指令编号重新下发（以 atlhyper 的名义）。
// 下发前先记一步「接着做」带上新的指令编号（写不进就不发）：再重启时能按这个编号查到这一次。
// 入队了返回 true（执行权交给 await）；没入队记没下发（集群没有改动），返回 false，执行权仍在调用方
func (s *PlanService) relaunch(plan *model.ActionPlan, snap *cluster.ClusterSnapshot) bool {
	cmdID := uuid.NewString()
	if !s.transition(plan.ID, model.PlanExecuting, model.PlanExecuting, actorSystem, cmdID, model.PlanCodeResumed) {
		return false
	}
	if err := s.issue(s.ctx, refFor(plan, snap), plan.Change, cmdID, 0); err != nil {
		if s.ctx.Err() == nil {
			log.Warn("重新下发没能入队，记没下发", "plan", plan.ID, "err", err)
			s.settleStep(plan.ID, model.PlanExecuting, model.PlanFailed, cmdID, model.PlanCodeNotIssued)
		}
		return false
	}
	s.await(plan.ID, cmdID)
	return true
}

// errNotIssued 指令没能下发（指令历史写不进、入队失败、集群不在线等）：集群没有改动
var errNotIssued = errors.New("指令没能下发")

// runSync 用调用方给的指令号（已记进方案的步骤）下发并等结果（改回去用：在观察循环里同步做）。
// 没能下发时返回的错误满足 errors.Is(err, errNotIssued)
func (s *PlanService) runSync(ctx context.Context, plan *model.ActionPlan, snap *cluster.ClusterSnapshot, c model.PlanChange, cmdID string) error {
	if err := s.issue(ctx, refFor(plan, snap), c, cmdID, 0); err != nil {
		return fmt.Errorf("%w: %w", errNotIssued, err)
	}
	res, err := s.cmds.WaitCommandResult(ctx, cmdID, commandTimeout)
	if err != nil {
		return err
	}
	return failedResult(res)
}

// transition 状态 from → to 并追加一步（这一步记现在的时刻）；写成了返回 true。
// 状态已经被别人改过（影响 0 行）或读写出错时什么都没写，返回 false
func (s *PlanService) transition(id, from, to, actor, cmdID, code string) bool {
	ok, _ := s.writeStepNow(id, from, database.ActionPlanStep{At: s.now().UTC(), Status: to, Actor: actor, CommandID: cmdID, Code: code})
	return ok
}

// pendingResult 一个还没写进库的执行结果：从哪个状态出去、写哪一步（指令号与拿到结果的时刻都是原来的）
type pendingResult struct {
	from string
	step database.ActionPlanStep
}

// errResultPending 执行结果写库出错，留在本进程里等观察循环补写
var errResultPending = errors.New("执行结果还没写进库，等补写")

// settleStep 把已经知道的执行结果写成 from → to 的一步（atlhyper 记的）。写库出错时把这一步原样留在本进程里，
// 观察循环每轮先补写，期间不碰这个方案、不重新执行，返回 errResultPending；影响 0 行（状态已被别处改过）时以库里的为准
func (s *PlanService) settleStep(id, from, to, cmdID, code string) error {
	step := database.ActionPlanStep{At: s.now().UTC(), Status: to, Actor: actorSystem, CommandID: cmdID, Code: code}
	if _, err := s.writeStepNow(id, from, step); err != nil {
		s.runningMu.Lock()
		if s.pendingResults == nil {
			s.pendingResults = map[string]pendingResult{}
		}
		s.pendingResults[id] = pendingResult{from: from, step: step}
		s.runningMu.Unlock()
		log.Warn("方案的执行结果没写进库，之后只补写、不重新执行", "plan", id, "to", to, "command", cmdID)
		return errResultPending
	}
	return nil
}

// retryPendingResults 观察循环每轮先补写还没写进库的执行结果：写成了、或方案已被别处改成别的状态（以库里的为准，丢掉）都不再留；
// 仍写不进的留到下一轮
func (s *PlanService) retryPendingResults(ctx context.Context) {
	s.runningMu.Lock()
	pending := maps.Clone(s.pendingResults)
	s.runningMu.Unlock()
	for id, r := range pending {
		if ctx.Err() != nil {
			return
		}
		ok, err := s.writeStep(ctx, id, r.from, r.step)
		if err != nil {
			continue
		}
		if !ok {
			log.Info("补写执行结果之前方案已被改成别的状态，以库里的为准", "plan", id, "to", r.step.Status)
		}
		s.runningMu.Lock()
		delete(s.pendingResults, id)
		s.runningMu.Unlock()
	}
}

func (s *PlanService) writeStepNow(id, from string, step database.ActionPlanStep, also ...func(*database.ActionPlan)) (bool, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), 10*time.Second)
	defer cancel()
	return s.writeStep(ctx, id, from, step, also...)
}

// writeStep 方案仍在 from 时改成 step.Status 并追加这一步（also 另改这一行的别的字段），写成了记时间线、有结果的通知；
// 返回 (true, nil) 写成了，(false, nil) 方案不在了或已不在 from（影响 0 行），(false, err) 读写出错
func (s *PlanService) writeStep(ctx context.Context, id, from string, step database.ActionPlanStep, also ...func(*database.ActionPlan)) (bool, error) {
	row, err := s.repo.Get(ctx, id)
	if err != nil {
		log.Error("读方案失败", "plan", id, "err", err)
		return false, err
	}
	if row == nil || row.Status != from {
		return false, nil
	}
	row.Status, row.UpdatedAt = step.Status, step.At
	if from == model.PlanRollingBack && step.Status == model.PlanRolledBack {
		row.AfterRollback = model.PlanAfterRollbackWatching // 不论从哪条路记成已改回，都接着看服务好没好
	}
	for _, change := range also {
		change(row)
	}
	write := s.repo.Transition
	if !model.PlanIsOpen(step.Status) { // 下结论：判完到写下之间刚到的回执在同一个事务里补上
		write = func(ctx context.Context, p *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
			return s.repo.Conclude(ctx, p, from, step, NoteLateReceipt)
		}
	}
	ok, err := write(ctx, row, from, step)
	if err != nil {
		log.Error("改方案状态失败", "plan", id, "to", step.Status, "err", err)
		return false, err
	}
	if !ok {
		return false, nil
	}
	extra, err := model.ParsePlanStepExtra(step.DetailJSON)
	if err != nil {
		log.Warn("方案这一步的附带内容读不出来", "plan", id, "err", err)
	}
	execution := s.executionAt(ctx, row, step.Status)
	s.recordTimelineWith(ctx, row, step.At, step.Status, "", step.Code, stepFacts{extra: extra, execution: execution})
	if kind, notify := activityKindOf(row, step.Status, step.Code); notify {
		change := changeKindOf(row)
		s.publish(kind, row.IncidentID, step.Actor, aiops.PlanActivity{ID: row.ID, Title: planNoticeTitle(row, change), Target: row.TargetKey, Code: step.Code, Change: change, TakenOver: extra.TakenOver, Execution: execution})
	}
	return true, nil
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

// Get 见 Planner
func (s *PlanService) Get(ctx context.Context, id string) (*model.ActionPlan, error) {
	_, plan, err := s.load(ctx, id)
	return plan, err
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
	if p.Status == model.PlanProposed {
		if deadline := detachedDeadline(row); !deadline.IsZero() {
			p.ExpiresAt = deadline.UTC().Format(time.RFC3339)
		}
		var snap *cluster.ClusterSnapshot
		var snapErr error
		if p.Change.IsReadOnly() {
			p.Reversible, p.IrreversibleReason = false, model.PlanIrreversibleReadOnly
		} else if snap, snapErr = s.snaps.GetSnapshot(p.ClusterID); snapErr == nil {
			if snap != nil {
				p.Impact, p.Argo, p.HPA = impactOf(snap, p.Change), argoOf(snap, p.Change), HPAFor(snap, p.Change)
			}
			// 还没有快照时批准照样执行、记不下原值，与这一类没采到同样说核对不了
			p.Reversible, p.IrreversibleReason = reversibility(snap, p.Change)
		} else if !p.Reversible && !p.Change.Reversible() {
			p.IrreversibleReason = model.PlanIrreversibleRestart
		}
		p.Gaps = s.gapsOf(ctx, p, snap, snapErr)
		if !p.Change.IsReadOnly() {
			if p.PreviousUnverified, err = s.unverifiedOn(ctx, p); err != nil {
				return nil, err
			}
		}
	}
	steps, err := s.repo.Steps(ctx, row.ID)
	if err != nil {
		return nil, err
	}
	if err := fillSteps(p, steps); err != nil {
		return nil, err
	}
	p.FillFacts(s.recoveryFor(ctx, p))
	p.Withdrawable = s.withdrawable(ctx, p)
	p.FillVerification()
	if keepsChange(p) {
		if snap, err := s.snaps.GetSnapshot(p.ClusterID); err == nil {
			match, known := currentMatches(snap, p.Change)
			p.ChangeGone = known && !match
		}
	}
	if p.Result, err = s.captureResult(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

// fillSteps 把库里的步骤填进方案
func fillSteps(p *model.ActionPlan, steps []database.ActionPlanStep) error {
	p.Steps = make([]model.PlanStep, len(steps))
	for i, st := range steps {
		p.Steps[i] = model.PlanStep{At: st.At.UTC().Format(time.RFC3339), Status: st.Status, Actor: st.Actor, CommandID: st.CommandID, Code: st.Code}
		unmet, err := model.ParseUnmet(st.UnmetJSON)
		if err != nil {
			return fmt.Errorf("方案 %s 第 %d 步没达标的条件: %w", p.ID, st.Seq, err)
		}
		p.Steps[i].Unmet = unmet
		extra, err := model.ParsePlanStepExtra(st.DetailJSON)
		if err != nil {
			return fmt.Errorf("方案 %s 第 %d 步的附带内容: %w", p.ID, st.Seq, err)
		}
		p.Steps[i].Note, p.Steps[i].TakenOver = extra.Note, extra.TakenOver
		if st.ConfirmedBy != "" {
			p.ConfirmedBy = st.ConfirmedBy // 下结论的那一步（只有一步会记）
		}
	}
	return nil
}

// recoveryFor 方案挂的事件现在恢复了没有；不挂事件、没执行过、读不到时为 nil
func (s *PlanService) recoveryFor(ctx context.Context, p *model.ActionPlan) *aiops.IncidentRecovery {
	if p.IncidentID == "" || p.Status == model.PlanProposed || p.Change.IsReadOnly() {
		return nil
	}
	inc, err := s.incidents.GetByID(ctx, p.IncidentID)
	if err != nil {
		log.Warn("读方案挂的事件失败，说不上恢复与它有没有关系", "plan", p.ID, "incident", p.IncidentID, "err", err)
		return nil
	}
	if inc == nil {
		return nil
	}
	r := aiops.RecoveryOf(aiops.EntityState(inc.State), inc.ResolvedAt != nil, inc.CloseReason, inc.StartedAt, inc.DurationS)
	return &r
}

// executionAt 方案走到 status 这一步时，说的那条指令（已改回、改回失败说的是改回去那条，其余是改动那条）执行没有、凭什么知道的；
// 时间线与通知按它写，⛔ 不把「现值相符」写成「执行完成」。读不到步骤时为空串（不写这一句）
func (s *PlanService) executionAt(ctx context.Context, row *database.ActionPlan, status string) string {
	steps, err := s.repo.Steps(ctx, row.ID)
	if err != nil {
		log.Warn("读方案的步骤失败，时间线与通知不写执行没有", "plan", row.ID, "err", err)
		return ""
	}
	facts, err := FactsOf(row, steps, aiops.IncidentRecovery{})
	if err != nil {
		log.Warn("方案读不出来，时间线与通知不写执行没有", "plan", row.ID, "err", err)
		return ""
	}
	if status == model.PlanRolledBack || status == model.PlanRollbackFailed {
		return facts.Rollback
	}
	return facts.Execution
}

// FactsOf 库里的一份方案的三件事（事件列表判「按方案恢复」用，与方案详情同一个判断）
func FactsOf(row *database.ActionPlan, steps []database.ActionPlanStep, r aiops.IncidentRecovery) (model.PlanFacts, error) {
	p, err := fromRow(row)
	if err != nil {
		return model.PlanFacts{}, err
	}
	if err := fillSteps(p, steps); err != nil {
		return model.PlanFacts{}, err
	}
	p.FillFacts(&r)
	return p.Facts, nil
}

// keepsChange 方案结束时改动留在对象上：达标的，与没达标、因为同一对象另开了一起事件而没有改回的（只读的没有改动）
func keepsChange(p *model.ActionPlan) bool {
	if p.Change.IsReadOnly() {
		return false
	}
	if st := p.ConclusionStep(); p.Status == model.PlanFailed && st != nil {
		return st.Code == model.PlanCodeIncidentReopened
	}
	return p.Status == model.PlanSucceeded
}

// changeKindOf 方案的改动类型（读不出来为空串：只影响通知的叫法）
func changeKindOf(row *database.ActionPlan) string {
	var c struct {
		Kind string `json:"kind"`
	}
	_ = json.Unmarshal([]byte(row.ChangeJSON), &c) // 读不出时为空串：通知照样发，只是不按改动类型写
	return c.Kind
}

// executingCommand 方案「执行中」那一步下发的指令编号；没有时为空
func executingCommand(p *model.ActionPlan) string {
	for _, st := range p.Steps {
		if st.Status == model.PlanExecuting && st.CommandID != "" {
			return st.CommandID
		}
	}
	return ""
}

func newPlanID() (string, error) {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("生成方案编号: %w", err)
	}
	return "plan-" + hex.EncodeToString(b), nil
}
