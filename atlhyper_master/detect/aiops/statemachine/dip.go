// atlhyper_master_v2/aiops/statemachine/dip.go
// 保持期的计时：出口条件满足时接着计，不满足时清零；只有升级的计时容许短暂掉下来
package statemachine

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// escalatedDip 升级的计时里容许短暂掉下来这么久
const escalatedDip = 75 * time.Second

// keepHold 这一轮满足通往 to 的条件：没在计、或原来计的是别的出口时从现在计起
func keepHold(entry *aiops.StateMachineEntry, to aiops.EntityState, now time.Time) {
	if to == aiops.StateIncident {
		entry.EscalationMetAt = now.Unix()
	}
	if entry.ConditionMetSince == 0 || entry.ConditionTarget != to {
		entry.ConditionMetSince, entry.ConditionTarget = now.Unix(), to
	}
}

// dropHold 这一轮哪个出口都不满足：清零。正在往升级计时、离上一次够线不到 escalatedDip 的留着，不从头来：
// 反复崩溃的容器每次起来会就绪几十秒，每次都清零就永远升不了级。只有升级这样：开事件也容忍的话，抖一下的会开出误报
func dropHold(entry *aiops.StateMachineEntry, now time.Time) {
	if entry.CurrentState == aiops.StateWarning && entry.ConditionTarget == aiops.StateIncident && entry.ConditionMetSince != 0 &&
		now.Sub(time.Unix(entry.EscalationMetAt, 0)) <= escalatedDip {
		return
	}
	entry.ConditionMetSince, entry.ConditionTarget = 0, ""
}
