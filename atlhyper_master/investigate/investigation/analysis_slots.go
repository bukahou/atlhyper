// 自动深度调查同时最多查几起：一下子开出很多起事件时，超出的排队，等前面的查完再开始。
// 人点的不排队、也不占名额：点的人在等结果
package investigation

import (
	"AtlHyper/atlhyper_master/shared/aiops"
)

// autoSlots 自动调查的名额，容量 = 同时最多几起；nil = 不限
type autoSlots chan struct{}

// SetMaxAutoInvestigations 自动深度调查同时最多几起（须 > 0；在开始接收触发之前调用）
func (e *Enricher) SetMaxAutoInvestigations(limit int) { e.autoSlots = make(autoSlots, limit) }

// tryAcquire 不用等就能开始时 ok = true，结束时调 release；人点的总是能开始
func (s autoSlots) tryAcquire(req AnalysisRequest) (release func(), ok bool) {
	if s == nil || req.Trigger == aiops.TriggerManual {
		return func() {}, true
	}
	select {
	case s <- struct{}{}:
		return s.release, true
	default:
		return func() {}, false
	}
}

func (s autoSlots) release() { <-s }

// waitForSlot 等到一个名额再开始（先排的先轮到），没开始时 started = false：
// 排队时情况变了、轮到时已不该查的（dueStill）不开始，名额让给下一起；
// 停机时登记为结束、不调模型，重启后按没做的再定；被人点的那次接过去时直接退出，进行中的状态归那一次
func (e *Enricher) waitForSlot(entry *AnalysisJob, req AnalysisRequest) (release func(), started bool) {
	select {
	case e.autoSlots <- struct{}{}:
		// 停机时前面的也在结束，名额与停机会同时等到：不开始
		if !e.stopping() && e.dueStill(entry, req) && e.jobs.begin(entry) {
			return e.autoSlots.release, true
		}
		e.autoSlots.release()
	case <-entry.replaced:
	case <-e.lifetime().Done():
	}
	switch {
	case !e.jobs.isCurrent(entry):
		log.Info("排队的自动调查不查了：由人点的那次接过去，或轮到时已不该查", "incident", entry.IncidentID)
	case e.jobs.begin(entry):
		e.jobs.finish(entry.IncidentID, errStopping)
		log.Info("停机，排队的自动调查没有开始", "incident", entry.IncidentID)
	}
	return nil, false
}

// autoOrigin 自动调查的来历：带出它的后台触发与那次触发
type autoOrigin struct {
	bt  *backgroundTrigger
	evt triggerEvent
}

// dueStill 轮到时还该不该查。不该查的（原因 recheckQueued 已记进时间线）从进行中的状态里拿掉：没开始，不是没查完。
// 已被人点的那次接过去、或正在停机的不判，由 begin 与停机的那条路处理
func (e *Enricher) dueStill(entry *AnalysisJob, req AnalysisRequest) bool {
	if req.auto == nil || e.stopping() || !e.jobs.isCurrent(entry) || req.auto.bt.recheckQueued(req.auto.evt, req) {
		return true
	}
	e.jobs.drop(entry)
	return false
}
