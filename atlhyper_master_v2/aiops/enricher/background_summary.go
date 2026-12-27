// background_summary.go 自动摘要：排队、逐份执行、存下结果，失败时交代原因。

package enricher

import (
	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/aiops"
	"context"
	"errors"
	"sync"
	"time"
)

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

	log.Info("后台分析完成", "incident", evt.IncidentID, "verdict", result.QuickLook.Verdict)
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
