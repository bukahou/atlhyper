// atlhyper_master_v2/notifier/silence/silence.go
// 静默匹配（纯函数）：给定时刻，一条告警是否落在某条静默里
package silence

import (
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/subject"
	"AtlHyper/atlhyper_master/store/database"
)

// 静默的状态，由时间算出，不落库
const (
	StatePending = "pending" // 还没开始
	StateActive  = "active"  // 生效中
	StateExpired = "expired" // 已结束
)

// State 静默在给定时刻的状态。区间是 [StartsAt, EndsAt)：结束时刻本身已不在静默内。
//
// 先看结束时间：还没开始就被提前结束的静默（EndsAt 早于 StartsAt）是「已结束」，不会再生效
func State(silence *database.NotifySilence, now time.Time) string {
	switch {
	case !now.Before(silence.EndsAt):
		return StateExpired
	case now.Before(silence.StartsAt):
		return StatePending
	default:
		return StateActive
	}
}

// Matches 这条静默此刻是否压住这条告警：静默生效中，且集群、命名空间、主体三个条件都满足（怎么比见 subject.Scope）
func Matches(silence *database.NotifySilence, a *alert.Alert, now time.Time) bool {
	if State(silence, now) != StateActive {
		return false
	}
	return subject.Scope{ClusterID: silence.ClusterID, Namespace: silence.Namespace, Subject: silence.Subject}.
		Covers(a.ClusterID, a.Label(alert.LabelNamespace), a.Label(alert.LabelSubject))
}

// Match 返回压住这条告警的静默的 id；没有则为 0。
// 多条都命中时取 id 最小的，结果不随列表顺序变化
func Match(silences []*database.NotifySilence, a *alert.Alert, now time.Time) int64 {
	var matched int64
	for _, silence := range silences {
		if !Matches(silence, a, now) {
			continue
		}
		if matched == 0 || silence.ID < matched {
			matched = silence.ID
		}
	}
	return matched
}
