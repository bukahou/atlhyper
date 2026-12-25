// atlhyper_master_v2/alertcond/clearing.go
// 条件与自带检测开的事件：进行中、已回到线内、正在等保持期进入恢复观察时，回到线内的时刻与保持到哪一刻
package alertcond

import "time"

// ClearingOf 这起事件（这条条件或自带检测自己开的、还在进行中）是不是已回到线内、正在等保持期：回到线内的时刻与保持到哪一刻进入恢复观察。
// 不是这里开的、并进了别的事件、不在进行中、还没回到线内、重启后还没判过一轮（不知道要保持多久）时 ok = false。
// 与状态机的 ClearingOf 同一个意思（引擎合在一起给事件页、通知与自动调查用）
func (s *Service) ClearingOf(clusterID, subjectKey, incidentID string) (since, confirmAt time.Time, ok bool) {
	if incidentID == "" {
		return time.Time{}, time.Time{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.states {
		if st.incidentID != incidentID || st.clusterID != clusterID || st.subject != subjectKey {
			continue
		}
		if st.phase != phaseFiring || st.clearSince.IsZero() || st.exitHold <= 0 {
			return time.Time{}, time.Time{}, false
		}
		return st.clearSince, st.clearSince.Add(st.exitHold), true
	}
	return time.Time{}, time.Time{}, false
}

// MetricProbeFailures 盯外部探测连续失败次数的指标（恢复的规则与别的指标不同，见 RecoveryHoldOf）
const MetricProbeFailures = "probe.consecutive_failures"

// RecoveryHoldOf 事件进行中回到线内多久进入恢复观察；strict = 这段时间里每一次都要正常（写给人与模型看的说明从这里取）
func RecoveryHoldOf(metric, op string) (hold time.Duration, strict bool) {
	return recoveryOf(metric, op)
}
