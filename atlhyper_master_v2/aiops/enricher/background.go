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
	seen  map[string]time.Time // incidentID → 最后触发时间
	mu    sync.Mutex
	done  chan struct{}
}

// triggerEvent 触发事件
type triggerEvent struct {
	IncidentID string
	Severity   string
	Trigger    string // TriggerIncidentCreated / TriggerStateEscalated
	// Recurrence 这起事件复发过几次（大于 0 时按 recurrence_gate 节流）
	Recurrence int
}

// newBackgroundTrigger 创建后台触发器
func newBackgroundTrigger(enricher *Enricher, budgetRepo db.AIRoleBudgetRepository, location *time.Location) *backgroundTrigger {
	if location == nil {
		location = time.UTC
	}
	bt := &backgroundTrigger{
		enricher: enricher,
		location: location,
		queue:    make(chan triggerEvent, 64),
		seen:     make(map[string]time.Time),
		done:     make(chan struct{}),
	}
	if budgetRepo != nil {
		bt.budgets = budget.NewLedger(budgetRepo)
	}
	go bt.worker()
	return bt
}

// Submit 提交触发事件（非阻塞）
func (bt *backgroundTrigger) Submit(evt triggerEvent) {
	select {
	case bt.queue <- evt:
	default:
		log.Warn("后台分析队列已满，丢弃事件", "incident", evt.IncidentID)
	}
}

// Stop 停止后台触发器
func (bt *backgroundTrigger) Stop() {
	close(bt.done)
}

// worker 后台处理协程
func (bt *backgroundTrigger) worker() {
	for {
		select {
		case <-bt.done:
			return
		case evt := <-bt.queue:
			bt.process(evt)
		}
	}
}

// skipAuto 这次自动调查要不要跳过：复发后的升级按这一起事件的间隔与次数，新开的一起按同一对象同一条检测的每天上限
func (bt *backgroundTrigger) skipAuto(evt triggerEvent) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if evt.Recurrence > 0 {
		return bt.enricher.skipRecurrence(ctx, evt)
	}
	return bt.enricher.skipSubjectCap(ctx, evt)
}

// skipTestTool 主体在测试工具名单里的事件不自动调查（见 Enricher.skipTestTool）
func (bt *backgroundTrigger) skipTestTool(evt triggerEvent) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return bt.enricher.skipTestTool(ctx, evt.IncidentID)
}

// process 处理单个触发事件
func (bt *backgroundTrigger) process(evt triggerEvent) {
	// 0. 同一时刻一起出问题的一组：还说不准的先等（到点交回队列，不算已触发）
	wait, grouped := bt.enricher.coGroupGate(evt)
	if wait > 0 {
		log.Info("自动调查先等：同一时刻同一条检测开的事件可能归成一组", "incident", evt.IncidentID, "wait", wait.String())
		time.AfterFunc(wait, func() { bt.Submit(evt) })
		return
	}

	// 1. 去重：同一事件 5 分钟内不重复触发
	bt.mu.Lock()
	if last, ok := bt.seen[evt.IncidentID]; ok && time.Since(last) < 5*time.Minute {
		bt.mu.Unlock()
		log.Info("后台分析去重跳过（5分钟内已触发）", "incident", evt.IncidentID)
		return
	}
	bt.seen[evt.IncidentID] = time.Now()
	// 清理过期条目
	for id, t := range bt.seen {
		if time.Since(t) > 30*time.Minute {
			delete(bt.seen, id)
		}
	}
	bt.mu.Unlock()

	// 主体在测试工具名单里的：不自动调查，时间线记一条（同上，只记一次）
	if bt.skipTestTool(evt) {
		return
	}

	// 组里不是代表的：不查，时间线记一条（建事件与紧接着的升级只记一次：上面的去重先挡掉第二次）
	if grouped != "" {
		bt.enricher.skipGrouped(evt.IncidentID, grouped)
		return
	}

	// 复发后的升级：同一起事件刚自动调查过（或 24 小时内次数够了）不整套重跑，深度分析也不带出；
	// 新开的一起：同一个对象、同一条检测 24 小时内（跨事件算）自动调查够次数也不再查
	if bt.skipAuto(evt) {
		return
	}

	// 2. 后台分析（摘要）。做成了（或冷却挡下 = 同一起的摘要刚由别的一次做完）：深度分析照原来的规则带出；
	// 没做成（后台额度用完、严重度没到后台门槛、后台设为 off、读不出后台预算、调模型出错）：深度分析照样按它自己的规则判断，
	// 这时它就是这次自动调查本身，记成这次开立 / 升级的触发（复发限次与按对象的每天上限按它计数，见 autoRunsOf）
	if bt.summarize(evt) {
		bt.maybeTriggerAnalysis(evt)
		return
	}
	bt.maybeTriggerAnalysisAs(evt, evt.Trigger)
}

// summarize 后台分析：预算配置里的最低严重度 + 能不能调（跨日 / 跨月清零在 budget.Ledger 里；防止自动触发导致成本失控），再调模型。
// 能不能调与人点的调查同一处判断（额度用完而备用提供商可用时照常查）；严重度够、额度用完又没有可用备用的在时间线记一条（budget_skip.go）。
// 返回这起事件现在有没有摘要：做成了，或冷却挡下（同一起的摘要刚由别的一次做完，如人刚点过）
func (bt *backgroundTrigger) summarize(evt triggerEvent) bool {
	if bt.budgets != nil {
		current, err := bt.budgets.Current(context.Background(), "background")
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
		if !bt.enricher.autoCallable(evt.IncidentID, ai.RoleBackground) {
			return false
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	log.Info("后台自动分析触发", "incident", evt.IncidentID, "trigger", evt.Trigger)

	startedAt := time.Now()
	result, err := bt.enricher.SummarizeBackground(ctx, evt.IncidentID, evt.Trigger)
	if err != nil {
		bt.enricher.recordFailure(evt.IncidentID, failureOf(aiops.InvestigationRoleBackground, evt.Trigger, "", "", startedAt, err), err)
		bt.logFailure(evt.IncidentID, err)
		return errors.Is(err, ai.ErrCooldown)
	}
	bt.unconfigured.succeeded()

	log.Info("后台分析完成", "incident", evt.IncidentID, "summary_len", len(result.Summary))
	return true
}

// maybeTriggerAnalysis 检查是否需要触发 analysis 深度分析
func (bt *backgroundTrigger) maybeTriggerAnalysis(evt triggerEvent) {
	bt.maybeTriggerAnalysisAs(evt, TriggerAutoEscalation)
}

// maybeTriggerAnalysisAs 同上，记成 trigger 这种自动触发（模式、定时窗口、严重度、额度与备用提供商的规则相同）；返回带没带出
func (bt *backgroundTrigger) maybeTriggerAnalysisAs(evt triggerEvent, trigger string) bool {
	if bt.budgets == nil {
		return false
	}

	// 读取 analysis 角色的自动触发阈值（同时完成跨日 / 跨月清零）
	current, err := bt.budgets.Current(context.Background(), "analysis")
	if err != nil {
		log.Warn("读取深度分析预算失败，本次不自动触发", "incident", evt.IncidentID, "err", err)
		return false
	}
	if current == nil {
		return false
	}

	// 触发模式判断
	mode := current.AutoTriggerMode
	if mode == "" {
		mode = "auto"
	}
	switch mode {
	case "manual":
		log.Info("深度分析设为手动模式，跳过自动触发", "incident", evt.IncidentID)
		return false
	case "schedule":
		if !isWithinSchedule(current.ScheduleStartTime, current.ScheduleEndTime, time.Now().In(bt.location)) {
			log.Info("深度分析不在定时窗口内，跳过",
				"incident", evt.IncidentID,
				"window", current.ScheduleStartTime+"~"+current.ScheduleEndTime)
			return false
		}
	}

	minSeverity := current.AutoTriggerMinSeverity
	if minSeverity == "" || minSeverity == "off" {
		return false
	}

	if !meetsMinSeverity(evt.Severity, minSeverity) {
		return false
	}

	// 能不能调（额度、备用提供商）：与人点的调查同一处判断
	if !bt.enricher.autoCallable(evt.IncidentID, ai.RoleAnalysis) {
		return false
	}

	log.Info("触发 analysis 深度分析",
		"incident", evt.IncidentID,
		"severity", evt.Severity,
		"min_severity", minSeverity,
		"mode", mode)

	// 通过 Enricher.TriggerAnalysis 异步执行深度分析
	return bt.enricher.TriggerAnalysis(AnalysisRequest{IncidentID: evt.IncidentID, Trigger: trigger})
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
