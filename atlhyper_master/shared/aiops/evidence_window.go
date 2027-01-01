package aiops

import "time"

const (
	evidenceWindowBefore = 15 * time.Minute // 事件开始前多看一段：触发信号往往早于状态变化
	evidenceWindowAfter  = 5 * time.Minute  // 恢复后多看一段：收尾的事件
)

// EvidenceWindow 按时间关联证据（K8s 事件、错误）看哪一段：这一轮开始前一段，到异常结束后一段；end 为零值 = 仍在异常中，看到 now。
// 调查的上下文与事件页认「这起事件挂着哪几种错误」取同一段
func EvidenceWindow(start, end, now time.Time) (from, to time.Time) {
	from = start.Add(-evidenceWindowBefore)
	if end.IsZero() {
		return from, now
	}
	return from, end.Add(evidenceWindowAfter)
}
