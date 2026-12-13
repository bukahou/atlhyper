// atlhyper_master_v2/aiops/incident/timeline.go
// 事件时间线操作
package incident

import (
	"context"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
)

// timelineWrite 一条时间线写入。timestamp 是事情发生的时刻，重试时不变。
func (s *Store) timelineWrite(incidentID string, timestamp time.Time, eventType, entityKey, detail string) pendingWrite {
	return s.timelineEntryWrite(&database.AIOpsIncidentTimeline{
		IncidentID: incidentID,
		Timestamp:  timestamp,
		EventType:  eventType,
		EntityKey:  entityKey,
		Detail:     detail,
	})
}

// timelineEntryWrite 同上，整条记录由调用方组好
func (s *Store) timelineEntryWrite(entry *database.AIOpsIncidentTimeline) pendingWrite {
	eventType, incidentID := entry.EventType, entry.IncidentID
	return pendingWrite{"添加时间线 " + incidentID + " " + eventType, func(ctx context.Context) error {
		return s.repo.AddTimeline(ctx, entry)
	}}
}

// AddTimeline 外部调用添加时间线
func (s *Store) AddTimeline(ctx context.Context, incidentID string, timestamp time.Time, eventType, entityKey, detail string) {
	s.submit(ctx, s.timelineWrite(incidentID, timestamp, eventType, entityKey, detail))
}

// signalTimelineWrite 一条「异常检测」时间线：写明本次状态变化由哪些信号推动；有信号带单独的给模型写法时另存一份给模型的原文
func (s *Store) signalTimelineWrite(incidentID string, now time.Time, risk *aiops.EntityRisk) pendingWrite {
	entry := &database.AIOpsIncidentTimeline{IncidentID: incidentID, Timestamp: now, EventType: aiops.TimelineAnomalyDetected,
		EntityKey: risk.EntityKey, Detail: signalDetail(risk, humanSignalText)}
	if hasModelDetail(risk) {
		entry.ModelDetail = signalDetail(risk, aiops.RiskSignal.ForModel)
	}
	return s.timelineEntryWrite(entry)
}

func humanSignalText(sig aiops.RiskSignal) string { return sig.Detail }

// hasModelDetail 这一轮的信号里有没有单独的给模型写法
func hasModelDetail(risk *aiops.EntityRisk) bool {
	for _, sig := range risk.Signals {
		if sig.ModelDetail != "" {
			return true
		}
	}
	return false
}

// signalDetail 信号逐条以「；」连接（每条按 text 取给人或给模型的原文）；本地无异常时说明风险来自依赖传播
func signalDetail(risk *aiops.EntityRisk, text func(aiops.RiskSignal) string) string {
	if risk.RLocal == 0 || len(risk.Signals) == 0 {
		return propagationOnlyDetail
	}
	parts := make([]string, len(risk.Signals))
	for i, sig := range risk.Signals {
		parts[i] = text(sig)
	}
	return strings.Join(parts, "；")
}

// legacyRecoveryPrefix 2026-10-14 之前 recovery 以 state_change 记录，只能靠文案识别
const legacyRecoveryPrefix = "状态变更 → recovery"

// ActiveWindow 最后一次复发之后进入恢复观察的时刻（首个恢复记录；异常本身在这之前已结束，见 AnomalyEnd）。
// recovered=false 表示仍在异常中（或时间线未记录恢复）
func ActiveWindow(timeline []*database.AIOpsIncidentTimeline) (end time.Time, recovered bool) {
	sorted := make([]*database.AIOpsIncidentTimeline, len(timeline))
	copy(sorted, timeline)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Timestamp.Before(sorted[j].Timestamp) })

	for _, t := range sorted {
		switch {
		case t.EventType == aiops.TimelineRecurrence:
			end, recovered = time.Time{}, false
		case !recovered && isRecoveryEntry(t):
			end, recovered = t.Timestamp, true
		}
	}
	return end, recovered
}

// AnomalyEnd 异常段的结束时刻：最后一次复发之后的那一段风险回落的时刻（没记「风险回落」的旧数据取进入恢复观察的时刻）。
// recovered=false 表示仍在异常中（或时间线未记录恢复）。与 SegmentsOf 的段尾同一个口径
func AnomalyEnd(timeline []*database.AIOpsIncidentTimeline) (end time.Time, recovered bool) {
	sorted := make([]*database.AIOpsIncidentTimeline, len(timeline))
	copy(sorted, timeline)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Timestamp.Before(sorted[j].Timestamp) })

	cleared := false
	for _, t := range sorted {
		switch {
		case t.EventType == aiops.TimelineRecurrence:
			end, recovered, cleared = time.Time{}, false, false
		case recovered:
		case t.EventType == aiops.TimelineRiskCleared:
			end, cleared = t.Timestamp, true
		case isRecoveryEntry(t):
			if !cleared {
				end = t.Timestamp
			}
			recovered = true
		}
	}
	return end, recovered
}

// endsSegment 这一条是不是一段异常的结束：风险回落，或（没记风险回落的旧数据）进入恢复观察
func endsSegment(t *database.AIOpsIncidentTimeline) bool {
	return t.EventType == aiops.TimelineRiskCleared || isRecoveryEntry(t)
}

func isRecoveryEntry(t *database.AIOpsIncidentTimeline) bool {
	return t.EventType == aiops.TimelineRecoveryStarted ||
		(t.EventType == aiops.TimelineStateChange && strings.HasPrefix(t.Detail, legacyRecoveryPrefix))
}

// RecoveryStartedAt 事件进入恢复观察期的时刻：最后一次复发之后的首个恢复记录。
// ok=false 表示事件当前不在观察期，或时间线读不到。
//
// 状态机的条目只在内存里，Master 重启后据此取回观察期的起点，不从重启那一刻重新计观察期。
func (s *Store) RecoveryStartedAt(ctx context.Context, incidentID string) (startedAt time.Time, ok bool) {
	timeline, err := s.repo.GetTimeline(ctx, incidentID)
	if err != nil {
		log.Warn("读取事件时间线失败", "id", incidentID, "err", err)
		return time.Time{}, false
	}
	return ActiveWindow(timeline)
}

// OccurrenceTimes 事件每次「发生」的时刻（Unix 秒，从早到晚）：建事件的时刻 + 时间线里每次复发的时刻。
//
// Master 重启后状态机据此接着数「近 24 小时发生次数」；只留窗口内的由状态机负责。
// 时间线读不到时只返回建事件的时刻。
func (s *Store) OccurrenceTimes(ctx context.Context, incidentID string, startedAt time.Time) []int64 {
	times := []int64{startedAt.Unix()}
	timeline, err := s.repo.GetTimeline(ctx, incidentID)
	if err != nil {
		log.Warn("读取事件时间线失败", "id", incidentID, "err", err)
		return times
	}
	for _, entry := range timeline {
		if entry.EventType == aiops.TimelineRecurrence {
			times = append(times, entry.Timestamp.Unix())
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	return times
}
