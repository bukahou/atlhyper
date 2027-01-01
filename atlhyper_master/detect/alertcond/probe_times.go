// probe_times.go 看探测连续失败的：第一次没打开的那次、失败之后第一次打得开的那次，写事件的起止用
package alertcond

import "time"

// noteProbeOK 回到线内的这一段里记下失败之后第一次打得开的那次探测（读数带的，只有看探测连续失败的有）：
// 回到线内的计时清零（又过线、又失败过）时一起清，下一段重新取；最后一次失败滚出最近几次后读数不再带，记下的不变
func (st *condState) noteProbeOK(v verdict) {
	if st.clearSince.IsZero() {
		st.probeOKAt = time.Time{}
		return
	}
	if st.probeOKAt.IsZero() && v.has {
		st.probeOKAt = v.worst.recoveredAt
	}
}

// began 这一段从什么时候坏起：看探测连续失败的是第一次没打开的那次（过线要连着失败几次，总晚一点），别的是连续过线的起点
func (st *condState) began() time.Time {
	if from := st.failingFrom; !from.IsZero() && from.Before(st.breachSince) && from.After(st.recoveredSince()) {
		return from
	}
	return st.breachSince
}
