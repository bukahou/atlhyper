// atlhyper_master_v2/aiops/enricher/background.go
// 后台自动分析触发器
// 订阅事件变化（建事件 / 升级），根据严重度阈值自动触发 AI 分析
package enricher

import (
	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"context"
	"errors"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/budget"
	db "AtlHyper/atlhyper_master_v2/database"
)

// backgroundTrigger 后台分析触发器
type backgroundTrigger struct {
	enricher *Enricher
	budgets  *budget.Ledger // nil = 不做预算控制
	location *time.Location // 运维时区：解读深度分析的定时窗口

	unconfigured unconfiguredNotice // AI 没配时只提示一次

	queue chan triggerEvent

	// ctx 生命周期：Stop 时取消，工作协程与循环里每一步的上下文都从它派生（见 lifetime）
	ctx    context.Context
	cancel context.CancelFunc
	// lifeMu 守着 stopped：停止与入队互斥，停止之后不再有新的入队
	lifeMu  sync.Mutex
	stopped bool
	// loops 工作协程与摘要协程（停止后等它们退出，见 waitStopped）
	loops sync.WaitGroup

	// 去重（background_dedup.go）：同一起、同一种触发真的调过模型的时刻；被挡下后已在时间线记过的；
	// 测试工具名单 / 组里不是代表已在时间线记过的。都只在内存里，按 autoDedupRetention 清
	mu           sync.Mutex
	seen         map[autoDedupKey]time.Time
	blockedNoted map[autoDedupKey]time.Time
	skipNoted    map[skipNoteKey]time.Time
	// opened 排上了的开立（按事件）：同一步紧接着的升级不再另排（见 submitTransition）
	opened map[string]triggerEvent
	// pendingDue 排着、还没到点的自动深度分析（按事件，见 analysis_hold.go）
	pendingDue map[string]bool

	// analysisHold 自动深度分析从开立起先等多久（0 = 不等）；scheduleDue 到点交回队列（nil = time.AfterFunc，测试换成手动到点）
	analysisHold time.Duration
	scheduleDue  func(wait time.Duration, evt triggerEvent)

	// now 去重用的时钟；nil = time.Now（测试换成模拟的时钟）
	now func() time.Time

	// 摘要另排一个队列、由一个协程按顺序做（与原来一样一次一个），工作协程不等它：深度分析不排在摘要后面
	summaryOnce  sync.Once
	summaryQueue chan *summaryRun
	summaryWG    sync.WaitGroup // 排着与正在做的摘要
}

// summaryQueueSize 排着的摘要最多几个（与触发队列同样大）
const summaryQueueSize = 64

// summaryRun 排上的一次摘要。done 在做完（或没排上）时关闭；failed 为没做成（调模型出错、没排上等；冷却挡下不算，见 runSummary）
type summaryRun struct {
	evt  triggerEvent
	done chan struct{}
	// mu 摘要做完（finish）与并行的深度分析落库（saveAnalysis）互斥：两者谁先谁后，这次自动调查都落在库里的一行上
	mu     sync.Mutex
	failed bool
	// analysisReport 摘要还没结果时落库的那一份深度分析的编号（记成 auto_escalation）；摘要之后没做成时改记成这次的触发。没有为 0
	analysisReport int64
}

// finish 摘要做完（failed = 没做成），返回摘要还没结果时已落库的那一份深度分析的编号（没有为 0）
func (r *summaryRun) finish(failed bool) int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failed = failed
	close(r.done)
	return r.analysisReport
}

// saveAnalysis 并行的深度分析落库：摘要已确定没做成 ⇒ 记成这次开立 / 升级的触发（它就是这次自动调查）；
// 否则记成 trigger（auto_escalation，由摘要那一份代表这次自动调查），摘要还没结果时记下它的编号，摘要之后没做成由 finish 的调用方改记
func (r *summaryRun) saveAnalysis(trigger string, save func(trigger string) (int64, error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failedSoFar() {
		_, err := save(r.evt.Trigger)
		return err
	}
	id, err := save(trigger)
	if err == nil {
		select {
		case <-r.done:
		default:
			r.analysisReport = id
		}
	}
	return err
}

// failedSoFar 到这一刻为止摘要已经确定没做成（还在做的不算）
func (r *summaryRun) failedSoFar() bool {
	select {
	case <-r.done:
		return r.failed
	default:
		return false
	}
}

// triggerEvent 触发事件
type triggerEvent struct {
	IncidentID string
	Severity   string
	Trigger    string // TriggerIncidentCreated / TriggerStateEscalated
	// Recurrence 这起事件复发过几次（大于 0 时按 recurrence_gate 节流）
	Recurrence int
	// FromSeverity TriggerSeverityRaised：升档之前的那一档（判断是不是第一次够到深度分析的门槛）
	FromSeverity string
	// WeakOpening TriggerIncidentCreated：开立时只有一个弱信号撑着（aiops.IncidentTransition.WeakOpening），这次不自动调查
	WeakOpening bool
	// Expected 开立时是计划内的中断：不自动调查
	Expected bool
	// At 这次变化的时刻（开立即升级的两次变化时刻相同，见 submitTransition）；不从事件变化来的为零
	At time.Time
	// recurred 恢复之后又出问题：看之前因恢复而没给方案的结论要不要补上（withheld_advice.go），不是一次调查触发
	recurred bool
	// due 不为 nil：到点的那次自动深度分析（analysis_hold.go），前面的判断在排的时候已经做过
	due *dueAnalysis
}

// newBackgroundTrigger 创建后台触发器
func newBackgroundTrigger(enricher *Enricher, budgetRepo db.AIRoleBudgetRepository, location *time.Location) *backgroundTrigger {
	if location == nil {
		location = time.UTC
	}
	// 后台触发的生命周期挂在 Enricher 的下面：Enricher 停止时一起取消
	ctx, cancel := context.WithCancel(enricher.lifetime())
	bt := &backgroundTrigger{
		enricher:     enricher,
		location:     location,
		queue:        make(chan triggerEvent, 64),
		ctx:          ctx,
		cancel:       cancel,
		analysisHold: autoAnalysisHold,
	}
	if budgetRepo != nil {
		bt.budgets = budget.NewLedger(budgetRepo)
	}
	bt.loops.Add(1)
	go func() {
		defer bt.loops.Done()
		bt.worker()
	}()
	return bt
}

// errTriggerStopped 后台分析已停止，不再接新的调查
var errTriggerStopped = errors.New("后台分析已停止")

// errTriggerQueueFull 后台分析的队列满了，这次没有入队
var errTriggerQueueFull = errors.New("后台分析队列已满")

// Submit 提交触发事件（非阻塞）。停止之后（含停止前排下、停止后才到点的延时重投）一律拒绝并留痕
func (bt *backgroundTrigger) Submit(evt triggerEvent) error {
	bt.lifeMu.Lock()
	defer bt.lifeMu.Unlock()
	if bt.stopped {
		log.Warn("后台分析已停止，不再接新的调查", "incident", evt.IncidentID, "trigger", evt.Trigger)
		return errTriggerStopped
	}
	select {
	case bt.queue <- evt:
		return nil
	default:
		log.Warn("后台分析队列已满，丢弃事件", "incident", evt.IncidentID)
		return errTriggerQueueFull
	}
}

// Stop 停止后台触发器：先关闭入队，再取消生命周期（正在进行的读取随之返回）。可重复调用
func (bt *backgroundTrigger) Stop() {
	bt.lifeMu.Lock()
	bt.stopped = true
	bt.lifeMu.Unlock()
	if bt.cancel != nil {
		bt.cancel()
	}
}

// lifetime 循环里每一步的上下文都从它派生，Stop 时一起取消。
// 只有测试里按零值直接拼出来的触发器没有生命周期（也不会被停止），按不取消
func (bt *backgroundTrigger) lifetime() context.Context {
	if bt.ctx == nil {
		return context.Background()
	}
	return bt.ctx
}

// clockNow 去重用的当前时刻
func (bt *backgroundTrigger) clockNow() time.Time {
	if bt.now != nil {
		return bt.now()
	}
	return time.Now()
}

// worker 后台处理协程
func (bt *backgroundTrigger) worker() {
	life := bt.lifetime()
	for {
		select {
		case <-life.Done():
			return
		case evt := <-bt.queue:
			if life.Err() != nil {
				return // 停止与队列同时就绪时 select 随机挑一个：先看停没停
			}
			bt.process(evt)
		}
	}
}

// skipAuto 这次自动调查要不要跳过：复发后的升级按这一起事件的间隔与次数，新开的一起按同一对象同一条检测的每天上限
func (bt *backgroundTrigger) skipAuto(evt triggerEvent) bool {
	ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
	defer cancel()
	if evt.Recurrence > 0 {
		return bt.enricher.skipRecurrence(ctx, evt)
	}
	return bt.enricher.skipSubjectCap(ctx, evt)
}

// testToolSubject 主体在测试工具名单里的事件不自动调查（见 Enricher.testToolSubject）
func (bt *backgroundTrigger) testToolSubject(evt triggerEvent) bool {
	ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
	defer cancel()
	return bt.enricher.testToolSubject(ctx, evt.IncidentID)
}

// recordTestToolSkip 时间线记一条：主体在测试工具名单里，没有自动调查
func (bt *backgroundTrigger) recordTestToolSkip(evt triggerEvent) {
	ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
	defer cancel()
	bt.enricher.recordSkip(ctx, evt.IncidentID, time.Now(), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipTestTool})
}

// joinedElsewhere 这一起的调查该看别的那一起：组里不是代表的（grouped 为组编号，coGroupGate 给的）看代表，按依赖路径归到源头下的看源头。
// 时间线记一条（同一起、同一种只记一条）。触发时与深度分析真要带出时都用它：归并、归组在开立之后才算得出，先等的那一小段里可能已经变了。
// 已经开始的调查照查完
func (bt *backgroundTrigger) joinedElsewhere(evt triggerEvent, grouped string, now time.Time) bool {
	if grouped != "" {
		if bt.noteSkipOnce(evt.IncidentID, aiops.InvestigationSkipGrouped, now) {
			bt.enricher.skipGrouped(bt.lifetime(), evt.IncidentID, grouped)
		}
		return true
	}
	if root := bt.enricher.linkedRoot(evt.IncidentID); root != "" {
		if bt.noteSkipOnce(evt.IncidentID, aiops.InvestigationSkipLinked, now) {
			bt.enricher.skipLinked(bt.lifetime(), evt.IncidentID, root)
		}
		return true
	}
	return false
}

// process 处理单个触发事件
func (bt *backgroundTrigger) process(evt triggerEvent) {
	if evt.recurred {
		ctx, cancel := context.WithTimeout(bt.lifetime(), recordTimeout)
		defer cancel()
		bt.enricher.restoreWithheldAdvice(ctx, evt.IncidentID)
		return
	}
	if evt.due != nil {
		bt.runDueAnalysis(evt)
		return
	}
	if bt.skipExpected(evt, bt.clockNow()) {
		return
	}
	// 严重度升档：只有开立时没到、这一次第一次够到深度分析的自动门槛才算一次触发（不是的不留痕：本来就不该查）
	if evt.Trigger == TriggerSeverityRaised && !bt.firstReachesAnalysis(evt) {
		return
	}

	// 0. 同一时刻一起出问题的一组：还说不准的先等（到点交回队列，不算已触发）
	wait, grouped := bt.enricher.coGroupGate(evt)
	if wait > 0 {
		log.Info("自动调查先等：同一时刻同一条检测开的事件可能归成一组", "incident", evt.IncidentID, "wait", wait.String())
		time.AfterFunc(wait, func() { _ = bt.Submit(evt) }) // 到点时已停止的不再入队（Submit 留痕）
		return
	}

	// 1. 去重：同一起事件、同一种触发（开立挡开立、升级挡升级）5 分钟内真的调过模型的，这次不再查；
	// 挡下时在时间线记一条（同一个窗口只记一条）
	now := bt.clockNow()
	if last, note, blocked := bt.sameTriggerRan(evt, now); blocked {
		log.Info("后台分析去重跳过（同一种触发 5 分钟内已自动调查）", "incident", evt.IncidentID, "trigger", evt.Trigger, "last", last)
		if note {
			bt.recordSameTriggerSkip(evt, last, now)
		}
		return
	}

	// 主体在测试工具名单里的：不自动调查，时间线记一条（开立与之后的升级只记一条）
	if bt.testToolSubject(evt) {
		if bt.noteSkipOnce(evt.IncidentID, aiops.InvestigationSkipTestTool, now) {
			bt.recordTestToolSkip(evt)
		}
		return
	}

	// 组里不是代表的、按依赖路径归到源头下的：调查见代表 / 源头，不查，时间线记一条（同上，只记一条）
	if bt.joinedElsewhere(evt, grouped, now) {
		return
	}

	// 开立时只有一个弱信号的：开立这次不自动调查（weak_signal_gate.go）
	if bt.skipWeakOpening(evt, now) {
		return
	}

	// 复发后的升级：同一起事件刚自动调查过（或 24 小时内次数够了）不整套重跑，深度分析也不带出；
	// 新开的一起：同一个对象、同一条检测 24 小时内（跨事件算）自动调查够次数也不再查
	if bt.skipAuto(evt) {
		return
	}

	// 2. 后台分析（摘要）与深度分析互不等待：摘要排进自己的队列，深度分析照它自己的规则马上判断。
	// 摘要能做（额度、严重度门槛、开关都过了）：深度分析记成 auto_escalation（与摘要算同一次自动调查）；
	// 但它落库那一刻摘要已确定没做成（调模型出错等）时，改记成这次开立 / 升级的触发（它就是这次自动调查本身，复发限次与
	// 按对象的每天上限按它计数，见 autoRunsOf）。摘要不能做：深度分析直接记成这次的触发
	// 真的去调了模型（摘要排上了，或深度分析开始了）才占这种触发的去重窗口
	// 严重度升档的触发只补深度分析（摘要在开立 / 升级时已按后台分析的门槛做过或挡过）
	// 深度分析从开立起先等一小段（analysis_hold.go）：排到点的，到点带出时才占去重窗口
	if evt.Trigger != TriggerSeverityRaised && bt.summaryAllowed(evt) {
		run, queued := bt.enqueueSummary(evt)
		started := bt.autoAnalysis(evt, AnalysisRequest{IncidentID: evt.IncidentID, Trigger: TriggerAutoEscalation, alongside: run}, !queued)
		if queued || started {
			bt.markRan(evt, now)
		}
		return
	}
	if bt.autoAnalysis(evt, AnalysisRequest{IncidentID: evt.IncidentID, Trigger: evt.Trigger}, true) {
		bt.markRan(evt, now)
	}
}

// enqueueSummary 摘要排进队列（第一次用时起做摘要的协程）；队列满了不排，当作没做成（queued = false）
func (bt *backgroundTrigger) enqueueSummary(evt triggerEvent) (run *summaryRun, queued bool) {
	bt.summaryOnce.Do(func() {
		bt.summaryQueue = make(chan *summaryRun, summaryQueueSize)
		bt.loops.Add(1)
		go func() {
			defer bt.loops.Done()
			bt.summaryWorker()
		}()
	})
	run = &summaryRun{evt: evt, done: make(chan struct{})}
	bt.summaryWG.Add(1)
	select {
	case bt.summaryQueue <- run:
		return run, true
	default:
		log.Warn("后台摘要队列已满，这次不做摘要", "incident", evt.IncidentID)
		run.finish(true) // 还没发起深度分析，没有要改记的
		bt.summaryWG.Done()
		return run, false
	}
}

// summaryWorker 按顺序做排上的摘要
func (bt *backgroundTrigger) summaryWorker() {
	life := bt.lifetime()
	for {
		select {
		case <-life.Done():
			return
		case run := <-bt.summaryQueue:
			if life.Err() != nil {
				bt.settleUnstarted(run) // 停止与排上的同时就绪时 select 随机挑：先看停没停，停了不再调模型
				return
			}
			failed := !bt.runSummary(run.evt)
			if report := run.finish(failed); failed && report != 0 {
				bt.enricher.recountAnalysisAsAuto(report, run.evt)
			}
			bt.summaryWG.Done()
		}
	}
}

// waitSummaries 等排着与正在做的摘要都做完
func (bt *backgroundTrigger) waitSummaries() { bt.summaryWG.Wait() }

// waitStopped 停止之后：等工作协程与摘要协程退出（正在做的那个摘要随取消返回，不记「没有完成」），
// 再把排着还没开始的摘要了结：不调模型，按没做成了结（与正在做时被打断同一个处理）
func (bt *backgroundTrigger) waitStopped() {
	bt.loops.Wait()
	if bt.summaryQueue == nil {
		return
	}
	for {
		select {
		case run := <-bt.summaryQueue:
			bt.settleUnstarted(run)
		default:
			return
		}
	}
}

// settleUnstarted 停止时还没开始的摘要：不调模型，按没做成了结（并行的深度分析已存下时照常改记，与做了没做成同一个处理）
func (bt *backgroundTrigger) settleUnstarted(run *summaryRun) {
	if report := run.finish(true); report != 0 {
		bt.enricher.recountAnalysisAsAuto(report, run.evt)
	}
	bt.summaryWG.Done()
}

// summaryAllowed 这次能不能做后台分析：预算配置里的最低严重度 + 能不能调（跨日 / 跨月清零在 budget.Ledger 里；防止自动触发导致成本失控）。
// 能不能调与人点的调查同一处判断（额度用完而备用提供商可用时照常查）；严重度够、额度用完又没有可用备用的在时间线记一条（budget_skip.go）
func (bt *backgroundTrigger) summaryAllowed(evt triggerEvent) bool {
	if !bt.enricher.autoModelAllowed(bt.lifetime(), evt.IncidentID) {
		return false
	}
	if bt.budgets != nil {
		current, err := bt.budgets.Current(bt.lifetime(), "background")
		if err != nil {
			log.Warn("读取后台分析预算失败，本次不做后台分析", "incident", evt.IncidentID, "err", err)
			return false
		}
		if current != nil {
			minSeverity := current.AutoTriggerMinSeverity
			if minSeverity == "off" {
				log.Info("后台分析已禁用（配置=off）", "incident", evt.IncidentID)
				return false
			}
			if minSeverity != "" && !meetsMinSeverity(evt.Severity, minSeverity) {
				log.Info("严重度不足，跳过后台分析",
					"incident", evt.IncidentID,
					"severity", evt.Severity,
					"min", minSeverity)
				return false
			}
		}
		if !bt.enricher.autoCallable(bt.lifetime(), evt.IncidentID, ai.RoleBackground) {
			return false
		}
	}
	return true
}

// runSummary 调模型做摘要（时限从开始做算起，不含排队）。返回这起事件现在有没有摘要：做成了，或冷却挡下（同一起的摘要刚由别的一次做完，如人刚点过）
func (bt *backgroundTrigger) runSummary(evt triggerEvent) bool {
	ctx, cancel := context.WithTimeout(bt.lifetime(), 2*time.Minute)
	defer cancel()

	// 摘要可能排过队：调模型之前再看一次档位（这期间改成 0 档的不再做，按没做成计）
	if !bt.enricher.autoModelAllowed(ctx, evt.IncidentID) {
		return false
	}
	log.Info("后台自动分析触发", "incident", evt.IncidentID, "trigger", evt.Trigger)

	startedAt := time.Now()
	result, err := bt.enricher.SummarizeBackground(ctx, evt.IncidentID, evt.Trigger)
	if err != nil && bt.lifetime().Err() != nil {
		// 停机打断的不记「没有完成」：重启后接着定时按没定的接着查
		log.Info("停机，正在做的后台分析中断", "incident", evt.IncidentID, "err", err)
		return false
	}
	if err != nil {
		bt.enricher.recordFailure(evt.IncidentID, failureOf(aiops.InvestigationRoleBackground, evt.Trigger, "", "", startedAt, err), err)
		bt.logFailure(evt.IncidentID, err)
		return errors.Is(err, ai.ErrCooldown)
	}
	bt.unconfigured.succeeded()

	log.Info("后台分析完成", "incident", evt.IncidentID, "summary_len", len(result.Summary))
	return true
}

// firstReachesAnalysis 这次严重度升档是不是第一次够到深度分析的自动门槛：升档之前没到、升档之后到了（深度分析不是手动、门槛没关）。
// 峰值严重度只升不降，同一起事件对同一个门槛只会跨过一次；读不到预算时不算
func (bt *backgroundTrigger) firstReachesAnalysis(evt triggerEvent) bool {
	if bt.budgets == nil {
		return false
	}
	current, err := bt.budgets.Current(bt.lifetime(), "analysis")
	if err != nil || current == nil {
		if err != nil {
			log.Warn("读取深度分析预算失败，严重度升档这次不自动调查", "incident", evt.IncidentID, "err", err)
		}
		return false
	}
	minSeverity := current.AutoTriggerMinSeverity
	if current.AutoTriggerMode == "manual" || minSeverity == "" || minSeverity == "off" {
		return false
	}
	first := !meetsMinSeverity(evt.FromSeverity, minSeverity) && meetsMinSeverity(evt.Severity, minSeverity)
	if first {
		log.Info("严重度升档后第一次够到深度分析的门槛，自动调查一次", "incident", evt.IncidentID, "from", evt.FromSeverity, "to", evt.Severity, "min", minSeverity)
	}
	return first
}

// maybeTriggerAnalysisAs 看要不要自动深度分析，记成 trigger 这种自动触发（模式、定时窗口、严重度、额度与备用提供商的规则相同）；返回带没带出
func (bt *backgroundTrigger) maybeTriggerAnalysisAs(evt triggerEvent, trigger string) bool {
	return bt.maybeTriggerAnalysisReq(evt, AnalysisRequest{IncidentID: evt.IncidentID, Trigger: trigger})
}

// maybeTriggerAnalysisReq 同上，带出时发 req；名额满了排队的，轮到时照同一套规则再判一次（recheckQueued）
func (bt *backgroundTrigger) maybeTriggerAnalysisReq(evt triggerEvent, req AnalysisRequest) bool {
	if bt.analysisRefused(evt, req) != "" {
		return false
	}
	req.auto = &autoOrigin{bt: bt, evt: evt}
	log.Info("触发 analysis 深度分析", "incident", evt.IncidentID, "severity", evt.Severity)
	// 通过 Enricher.TriggerAnalysis 异步执行深度分析
	return bt.enricher.TriggerAnalysis(req)
}

// refusalNoted 不自动做深度分析，原因由那条规则自己记进了时间线（额度用完、归到别处、很快自己恢复、沿用上一份结论）
const refusalNoted = "noted"

// analysisRefused 自动深度分析现在该不该做：空串 = 该做；否则为什么不做——refusalNoted，或轮到排队的那次时要记的原因（InvestigationSkipQueue*，
// 触发那一刻不记：配置本来就不让查）。触发时与排队轮到时都走这里
func (bt *backgroundTrigger) analysisRefused(evt triggerEvent, req AnalysisRequest) string {
	if bt.budgets == nil {
		return aiops.InvestigationSkipQueueNotDue
	}
	if !bt.enricher.autoModelAllowed(bt.lifetime(), evt.IncidentID) {
		return aiops.InvestigationSkipQueueAutoOff
	}

	// 读取 analysis 角色的自动触发阈值（同时完成跨日 / 跨月清零）
	current, err := bt.budgets.Current(bt.lifetime(), "analysis")
	if err != nil {
		log.Warn("读取深度分析预算失败，本次不自动触发", "incident", evt.IncidentID, "err", err)
		return aiops.InvestigationSkipQueueNotDue
	}
	if current == nil {
		return aiops.InvestigationSkipQueueNotDue
	}

	// 触发模式判断
	switch current.AutoTriggerMode {
	case "manual":
		log.Info("深度分析设为手动模式，跳过自动触发", "incident", evt.IncidentID)
		return aiops.InvestigationSkipQueueNotDue
	case "schedule":
		if !isWithinSchedule(current.ScheduleStartTime, current.ScheduleEndTime, time.Now().In(bt.location)) {
			log.Info("深度分析不在定时窗口内，跳过",
				"incident", evt.IncidentID,
				"window", current.ScheduleStartTime+"~"+current.ScheduleEndTime)
			return aiops.InvestigationSkipQueueNotDue
		}
	}

	minSeverity := current.AutoTriggerMinSeverity
	if minSeverity == "" || minSeverity == "off" || !meetsMinSeverity(evt.Severity, minSeverity) {
		return aiops.InvestigationSkipQueueNotDue
	}

	// 能不能调（额度、备用提供商）：与人点的调查同一处判断
	if !bt.enricher.autoCallable(bt.lifetime(), evt.IncidentID, ai.RoleAnalysis) {
		return refusalNoted
	}

	// 触发之后（先等的那一小段里、排队时）才归进一组或归到源头下的：与触发时同一个判断
	_, grouped := bt.enricher.coGroupGate(evt)
	if bt.joinedElsewhere(evt, grouped, bt.clockNow()) {
		return refusalNoted
	}

	// 先等了一小段的：到点时风险已回落、很快自己恢复的不带出（analysis_hold.go）
	if bt.quickRecoveredAtDue(evt, req.heldDetail) {
		return refusalNoted
	}

	// 上一份结论还新、之后没有新的证据：沿用它，不再做一遍（fresh_conclusion_gate.go）
	if bt.reuseConclusion(evt, req.Trigger) {
		return refusalNoted
	}
	return ""
}

// recheckQueued 排队的自动深度分析轮到了：事件没关闭、照触发时的规则现在仍该做才开始（排队可能等上十几分钟，这期间档位、触发方式、
// 额度与事件都可能变了）。不开始的在时间线写明原因。读不到事件时不挡（照触发时的规则判）
func (bt *backgroundTrigger) recheckQueued(evt triggerEvent, req AnalysisRequest) bool {
	ctx, cancel := context.WithTimeout(bt.lifetime(), recordTimeout)
	defer cancel()
	refused := ""
	if inc, err := bt.enricher.incidentRepo.GetByID(ctx, evt.IncidentID); err != nil {
		log.Warn("排队的自动调查轮到时没读到事件，照别的规则判", "incident", evt.IncidentID, "err", err)
	} else if inc != nil && inc.ResolvedAt != nil {
		refused = aiops.InvestigationSkipQueueClosed
	}
	if refused == "" {
		if req.heldDetail != nil { // 先等过一小段的：事件详情是那时读的，重读一次再看是不是很快自己恢复
			evt, req = bt.withDetail(ctx, evt, req)
		}
		refused = bt.analysisRefused(evt, req)
	}
	if refused == "" {
		return true
	}
	log.Info("排队的自动调查轮到时已不该查，没有开始", "incident", evt.IncidentID, "reason", refused)
	if refused != refusalNoted {
		bt.enricher.recordSkip(ctx, evt.IncidentID, time.Now(), aiops.InvestigationSkip{Reason: refused})
	}
	return false
}

// isWithinSchedule 检查当前时间是否在定时窗口内（HH:MM 格式，支持跨午夜）
// now 要先换到运维时区：窗口是人按墙上时间填的
func isWithinSchedule(startTime, endTime string, now time.Time) bool {
	if startTime == "" || endTime == "" {
		return true // 未设置窗口时视为始终有效
	}
	nowMinutes := now.Hour()*60 + now.Minute()

	startMinutes := parseHHMM(startTime)
	endMinutes := parseHHMM(endTime)
	if startMinutes < 0 || endMinutes < 0 {
		return true // 格式错误时视为始终有效
	}

	if startMinutes <= endMinutes {
		// 不跨午夜：09:00 ~ 18:00
		return nowMinutes >= startMinutes && nowMinutes < endMinutes
	}
	// 跨午夜：22:00 ~ 06:00
	return nowMinutes >= startMinutes || nowMinutes < endMinutes
}

// parseHHMM 解析 "HH:MM" 格式为分钟数，失败返回 -1
func parseHHMM(s string) int {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return -1
	}
	return t.Hour()*60 + t.Minute()
}

// meetsMinSeverity 检查事件严重度是否达到最低阈值
func meetsMinSeverity(incidentSeverity, minSeverity string) bool {
	return severity.AtLeast(incidentSeverity, minSeverity)
}
