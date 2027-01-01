package statemachine

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// real_span.go 知道主体真的从哪一刻坏起、哪一刻好了的（aiops.RealSpan），事件的开始、结束按它，不按风险过线的时刻；
// 该等的时间照样要满，只是从真的那一刻算起

// usualLag 从真的坏起到风险过线，一般要这么久：数据半分钟查一次，再看一两次才算
const usualLag = time.Minute

// steadyRecheck 持续变差的开了之后再看多久。照窗口合计看的要看 escalatedHold：窗口里看着还坏，其实可能几分钟前就好了；
// 有每分钟的数时晚不过一两分钟
const steadyRecheck = 2 * time.Minute

// realOnset 建事件、复发：真的坏起的那一刻，比风险过线早的用它；不早于上一次恢复
func realOnset(entry *aiops.StateMachineEntry, to aiops.EntityState, risk *aiops.SubjectRisk, onset int64) int64 {
	if to != aiops.StateWarning || risk.Real == nil || risk.Real.From.IsZero() {
		return onset
	}
	return min(onset, max(risk.Real.From.Unix(), entry.RecoveryStartedAt))
}

// realEnd 进入恢复观察：真的好了的那一刻，比风险回落早的用它；不早于这一段的开始
func realEnd(entry *aiops.StateMachineEntry, risk *aiops.SubjectRisk, cleared int64) int64 {
	if risk.Real == nil || risk.Real.To.IsZero() || risk.Real.To.Unix() <= entry.EpisodeStartedAt {
		return cleared
	}
	return min(cleared, risk.Real.To.Unix())
}

// followReal 正在计的保持期从真的那一刻算起：
//   - 回落：从真的好了的那一刻
//   - 升级：坏得明显、现在还坏着的，开事件要等的（raisedHold）与升级要等的都从真的坏起算，一分不少，只是不再加上发现得晚的那一阵
//     （usualLag 以内的不算晚：连带坏的比源头早几秒升级，就会先说连带的、后说源头）。开了好一阵才够格升级的照旧从头等；
//     不明显的（持续变差）送来之前已经一分钟一分钟看满了，开了之后再看 steadyRecheck 是不是还没好
func followReal(entry *aiops.StateMachineEntry, to aiops.EntityState, risk *aiops.SubjectRisk) {
	real := risk.Real
	if real == nil || !real.ByMinute {
		return
	}
	switch {
	case to == aiops.StateRecovery && !real.To.IsZero():
		entry.ConditionMetSince = min(entry.ConditionMetSince, max(real.To.Unix(), entry.EpisodeStartedAt))
	case to == aiops.StateIncident && real.Sharp && !real.From.IsZero() && soonAfterOpening(entry):
		entry.ConditionMetSince = min(entry.ConditionMetSince, max(real.From.Unix(), entry.EpisodeStartedAt)+int64((raisedHold+usualLag).Seconds()))
	case to == aiops.StateIncident && real.Steady && len(entry.OccurrenceTimes) > 0:
		opened := entry.OccurrenceTimes[len(entry.OccurrenceTimes)-1]
		if entry.ConditionMetSince-opened <= int64(usualLag.Seconds()) {
			entry.ConditionMetSince = min(entry.ConditionMetSince, opened-int64((escalatedHold-steadyRecheck).Seconds()))
		}
	}
}

// soonAfterOpening 一开事件就够格升级了（正在计的是从那时起的）
func soonAfterOpening(entry *aiops.StateMachineEntry) bool {
	return entry.NoticedAt != 0 && entry.ConditionMetSince-entry.NoticedAt <= int64((raisedHold+usualLag).Seconds())
}

// onsetOfTransition 这次转换的异常起点：条件开始满足的时刻（建事件要持续 2 分钟，起点比开事件早 2 分钟），不是转换这一刻
func onsetOfTransition(entry *aiops.StateMachineEntry, now time.Time) int64 {
	if entry.ConditionMetSince != 0 && entry.ConditionMetSince < now.Unix() {
		return entry.ConditionMetSince
	}
	return now.Unix()
}

// recurOnset 恢复观察中这一次超门槛从什么时候开始：已经在计「回到警告」时取开始计的时刻，否则就是这一轮。
// 另开一起还是并在同一起按它判（与 transition 里的 onset 同一个时刻）
func recurOnset(entry *aiops.StateMachineEntry, now time.Time) int64 {
	if entry.ConditionMetSince != 0 && entry.ConditionTarget == aiops.StateWarning {
		return entry.ConditionMetSince
	}
	return now.Unix()
}
