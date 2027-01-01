package investigation

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// autoDedupWindow 同一起事件、同一种触发（开立 / 升级）真的调过模型之后这么久内，同一种触发不再自动调查
const autoDedupWindow = 5 * time.Minute

// autoDedupRetention 去重与「已在时间线记过」的内存记录留多久（远长于去重窗口，过了按时清掉）
const autoDedupRetention = 30 * time.Minute

// autoDedupKey 同一起事件的同一种触发
type autoDedupKey struct{ incidentID, trigger string }

// skipNoteKey 同一起事件的同一种「不自动调查」（测试工具名单、组里不是代表）
type skipNoteKey struct{ incidentID, reason string }

// sameTriggerRan 同一起、同一种触发在去重窗口内真的调过模型：返回那一次的时刻（blocked = true）。
// note 为这个窗口里还没在时间线上记过这一条（同一起、同一种触发在一个窗口里只记一条），返回 true 时当作已记
func (bt *backgroundTrigger) sameTriggerRan(evt triggerEvent, now time.Time) (last time.Time, note, blocked bool) {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	bt.pruneLocked(now)
	key := autoDedupKey{evt.IncidentID, evt.Trigger}
	last, ok := bt.seen[key]
	if !ok || now.Sub(last) >= autoDedupWindow {
		return time.Time{}, false, false
	}
	if noted, ok := bt.blockedNoted[key]; ok && !noted.Before(last) {
		return last, false, true
	}
	if bt.blockedNoted == nil {
		bt.blockedNoted = make(map[autoDedupKey]time.Time)
	}
	bt.blockedNoted[key] = now
	return last, true, true
}

// markRan 这一次真的去调了模型（摘要排上了，或深度分析开始了）：同一种触发从现在起占一个去重窗口。
// 没到门槛、没有额度、被跳过等没有调模型的不调这里，不占去重
func (bt *backgroundTrigger) markRan(evt triggerEvent, now time.Time) {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	if bt.seen == nil {
		bt.seen = make(map[autoDedupKey]time.Time)
	}
	bt.seen[autoDedupKey{evt.IncidentID, evt.Trigger}] = now
}

// noteSkipOnce 这起事件的这种「不自动调查」还没在时间线上记过：返回 true 并当作已记。
// 开立与之后的升级同样被跳过时只记一条
func (bt *backgroundTrigger) noteSkipOnce(incidentID, reason string, now time.Time) bool {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	bt.pruneLocked(now)
	key := skipNoteKey{incidentID, reason}
	if _, ok := bt.skipNoted[key]; ok {
		return false
	}
	if bt.skipNoted == nil {
		bt.skipNoted = make(map[skipNoteKey]time.Time)
	}
	bt.skipNoted[key] = now
	return true
}

// submitTransition 事件变化排进自动调查。开立即升级（告警条件、自带检测同一步发出开立与升级，时刻、严重度都相同）：
// 开立排上了的，同一步的升级是同一件事，不另排（不然两次都要先等、两次都去触发深度分析）。
// 开立只有一个弱信号（开立这次不查）、开立没排上、严重度变了、不是同一步的升级照常排
func (bt *backgroundTrigger) submitTransition(evt triggerEvent) {
	if evt.Trigger == aiops.TriggerStateEscalated && bt.openedTogether(evt) {
		log.Info("开立即升级：与开立排的是同一次自动调查，不另排", "incident", evt.IncidentID)
		return
	}
	if bt.Submit(evt) != nil || evt.Trigger != aiops.TriggerIncidentCreated || evt.WeakOpening || evt.At.IsZero() {
		return // 停止或队列满时 Submit 自己留痕
	}
	bt.mu.Lock()
	defer bt.mu.Unlock()
	if bt.opened == nil {
		bt.opened = make(map[string]triggerEvent)
	}
	bt.opened[evt.IncidentID] = evt
}

// openedTogether 这次升级与已排上的开立是同一步发出的（取出即删：一起事件的开立只抵一次升级）
func (bt *backgroundTrigger) openedTogether(evt triggerEvent) bool {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	created, ok := bt.opened[evt.IncidentID]
	if !ok {
		return false
	}
	delete(bt.opened, evt.IncidentID)
	return !evt.At.IsZero() && created.At.Equal(evt.At) && created.Severity == evt.Severity
}

// pruneLocked 清掉超过 autoDedupRetention 的记录（调用方持有 bt.mu）
func (bt *backgroundTrigger) pruneLocked(now time.Time) {
	for k, created := range bt.opened {
		if now.Sub(created.At) > autoDedupRetention {
			delete(bt.opened, k)
		}
	}
	for k, at := range bt.seen {
		if now.Sub(at) > autoDedupRetention {
			delete(bt.seen, k)
		}
	}
	for k, at := range bt.blockedNoted {
		if now.Sub(at) > autoDedupRetention {
			delete(bt.blockedNoted, k)
		}
	}
	for k, at := range bt.skipNoted {
		if now.Sub(at) > autoDedupRetention {
			delete(bt.skipNoted, k)
		}
	}
}

// recordSameTriggerSkip 同一种触发刚自动调查过、这次被挡下：时间线记一条（哪一种触发、上次在几点、间隔）
func (bt *backgroundTrigger) recordSameTriggerSkip(evt triggerEvent, last, now time.Time) {
	ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
	defer cancel()
	bt.enricher.recordSkip(ctx, evt.IncidentID, now, aiops.InvestigationSkip{
		Reason: aiops.InvestigationSkipSameTrigger, Trigger: evt.Trigger, LastAt: last.UTC(), AfterSeconds: int(autoDedupWindow.Seconds()),
	})
}
