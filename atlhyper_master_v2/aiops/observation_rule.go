package aiops

import (
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// 恢复观察期：期满且期间没有再出问题才关闭（风险状态机、告警条件与自带检测都按它）
const (
	// ObservationEscalated 升级到过「事件中」的风险状态机事件，以及告警条件与自带检测开的事件
	ObservationEscalated = 48 * time.Hour
	// ObservationNeverEscalated 风险状态机开的、只到过警告的事件
	ObservationNeverEscalated = 6 * time.Hour
	// ObservationExpected 计划内的中断：不另外观察，确认恢复（回到线内的保持期满）就关闭；维护时段里的最早到时段结束
	ObservationExpected = 0
)

// ObservationPeriodOf 这起事件的恢复观察期（与推进事件时同一条规则；升级到过「事件中」与 RecurRuleOf 同一个口径）；
// expected = 现在按计划内的中断算
func ObservationPeriodOf(source string, reachedIncident, expected bool) time.Duration {
	if expected {
		return ObservationExpected
	}
	if source == database.IncidentSourceDetected && !reachedIncident {
		return ObservationNeverEscalated
	}
	return ObservationEscalated
}

// IncidentObservation 恢复观察中的事件：观察期多长、从哪一刻起算、到哪一刻没再出问题就关闭（页面写明，规则在状态机与告警条件里）
type IncidentObservation struct {
	PeriodSeconds int64 `json:"periodSeconds"`
	// Since 进入恢复观察的时刻（时间线记的）；读不到为 null
	Since *time.Time `json:"since"`
	// CloseAt 预计关闭的时刻 = Since + 观察期（期间再出问题就不关），维护时段里恢复的最早到时段结束；Since 读不到为 null。
	// 主控停机过久后告警条件的事件从重启后重新计时，实际关闭会晚于它；关闭由定时检查做，也会晚一个检查周期以内
	CloseAt *time.Time `json:"closeAt"`
}

// ObservationOf 恢复观察中的事件的观察期与预计关闭时刻；不在恢复观察中为 nil
func ObservationOf(inc Incident, recoveredAt time.Time, known bool) *IncidentObservation {
	if inc.State != StateRecovery {
		return nil
	}
	period := ObservationPeriodOf(inc.Source, inc.EscalatedAt != nil, inc.IsExpected())
	out := &IncidentObservation{PeriodSeconds: int64(period / time.Second)}
	if known {
		since := recoveredAt.UTC()
		closeAt := since.Add(period)
		if x := inc.Expected; inc.IsExpected() && x.Kind == ExpectedKindWindow && x.Until.After(closeAt) {
			closeAt = x.Until.UTC() // 维护时段里恢复的，最早到时段结束才关（expected.WindowJudge）
		}
		out.Since, out.CloseAt = &since, &closeAt
	}
	return out
}
