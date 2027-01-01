package statemachine

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// pausedAtMost 开立、升级、复发正在计的，依据断得不到这么久只停表：遥测断断续续时，每断一次从头计就永远等不满
const pausedAtMost = 10 * time.Minute

// resumeHold 依据断过一阵、又回来了：抬升的扣掉断着的那一段接着计；断得太久的，与回落的（没看见的那一段说不定又坏过），从这一轮重新计
func resumeHold(entry *aiops.StateMachineEntry, to aiops.EntityState, now time.Time) {
	if gap := now.Unix() - entry.LastFreshAt; to != aiops.StateRecovery && gap <= int64(pausedAtMost.Seconds()) {
		entry.ConditionMetSince = min(entry.ConditionMetSince+gap, now.Unix())
		return
	}
	entry.ConditionMetSince = now.Unix()
}
