// atlhyper_master_v2/aiops/enricher/weak_signal_gate.go
// 开立时只有一个弱信号（低流量服务的一次失败这一类，判断在 aiops.SubjectRisk.OnlyOneWeakSignal）的事件：开立这次不自动调查，
// 时间线记一条为什么没查；升级时照常查（状态机对这类主体的升级要开立之后的新依据或独立的别的信号）。人点的调查不经这里
package investigation

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// skipWeakOpening 这次是不是「开立时只有一个弱信号」：是的话不查，时间线记一条（同一起只记一条），返回真
func (bt *backgroundTrigger) skipWeakOpening(evt triggerEvent, now time.Time) bool {
	if evt.Trigger != TriggerIncidentCreated || !evt.WeakOpening {
		return false
	}
	log.Info("开立时只有一个弱信号，这次不自动调查", "incident", evt.IncidentID)
	if bt.noteSkipOnce(evt.IncidentID, aiops.InvestigationSkipWeakSignal, now) {
		ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
		defer cancel()
		bt.enricher.recordSkip(ctx, evt.IncidentID, time.Now(), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipWeakSignal})
	}
	return true
}
