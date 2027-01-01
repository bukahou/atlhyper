package postmortem

import (
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// computeTimes 四个时间：发现 = 第一条异常 → 开立；通知 = 开立 → 第一次发出通知；
// 接手 = 第一次发出通知 → 第一次认领（没人认领时取第一次有人批准方案）；恢复 = 开立 → 风险回落（事件时长的终点，进入恢复观察还要再晚一个保持期）。算不出的为 nil。
// 失联关闭的事件不算恢复（aiops.RecoveryOf）：恢复为 nil，另记关闭的时刻
func computeTimes(d *aiops.IncidentDetail, firstNotified time.Time) model.PostmortemTimes {
	var t model.PostmortemTimes
	t.DetectSeconds = span(d.StartedAt, d.CreatedAt)
	if !firstNotified.IsZero() {
		t.NotifySeconds = span(d.CreatedAt, firstNotified)
		claimed := firstClaim(d.Timeline)
		if claimed.IsZero() {
			claimed = firstHumanApproval(d.Timeline)
		}
		if !claimed.IsZero() {
			t.AckSeconds = span(firstNotified, claimed)
		}
	}
	switch r := d.Recovery(); {
	case r.Lost && d.ResolvedAt != nil:
		at := d.ResolvedAt.UTC().Format(time.RFC3339)
		t.LostClosedAt = &at
	case r.Recovered && d.DurationS > 0:
		t.RecoverSeconds = span(d.CreatedAt, r.End)
	}
	return t
}

// ended 事件已经不在异常中（恢复观察或已关闭，含失联关闭的）：之后才能起草、确认复盘
func ended(state aiops.EntityState) bool {
	return state == aiops.StateRecovery || state == aiops.StateStable
}

func firstClaim(items []*aiops.IncidentTimeline) time.Time {
	var at time.Time
	for _, it := range items {
		if it.EventType == aiops.TimelineClaimed && (at.IsZero() || it.Timestamp.Before(at)) {
			at = it.Timestamp
		}
	}
	return at
}

// firstHumanApproval 第一次有人批准方案的时刻（AtlHyper 按白名单自己执行的不算有人接手）；没有为零值
func firstHumanApproval(items []*aiops.IncidentTimeline) time.Time {
	var at time.Time
	for _, it := range items {
		if it.EventType != aiops.TimelinePlanApproved || (!at.IsZero() && !it.Timestamp.Before(at)) {
			continue
		}
		var step aiops.PlanStepDetail
		if json.Unmarshal([]byte(it.Detail), &step) != nil || step.Actor == "" || step.Actor == model.PlanActorSystem {
			continue
		}
		at = it.Timestamp
	}
	return at
}

// span from → to 的秒数；先后颠倒（如开立前就认领）记 0
func span(from, to time.Time) *int64 {
	if from.IsZero() || to.IsZero() {
		return nil
	}
	s := int64(to.Sub(from).Seconds())
	if s < 0 {
		s = 0
	}
	return &s
}
