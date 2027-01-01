// atlhyper_master_v2/aiops/enricher/background.go
// 后台自动分析触发器
// 订阅事件变化（建事件 / 升级），根据严重度阈值自动触发 AI 分析
package investigation

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"context"
	"errors"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/budget"
	db "AtlHyper/atlhyper_master/store/database"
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
	// NewVersionDown 坏的只是没起来的新版本：没影响到人，严重度停在「中」（aiops.NewVersionCeiling），可是原因多半就写在它的日志里，
	// 照「高」过自动调查的门槛
	NewVersionDown bool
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
		if evt.Trigger == TriggerStateEscalated {
			wait += time.Millisecond // 开了马上就升级的，两个等到同一个时刻：开立的先走，查的是哪一种触发不看运气
		}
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

	// 这一段已经查出过结论、没有新的情况：深度分析与摘要都不再做（fresh_conclusion_gate.go）
	if bt.concludedAlready(evt) {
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
