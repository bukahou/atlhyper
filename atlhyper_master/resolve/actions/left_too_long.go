package actions

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 搁置太久：主控停了很久才起来、或还原了一份方案没做完时做的备份，库里还写着观察中 / 改回去中 / 执行中，而期限早就过了。
// 这段时间没人看着，后来发生过什么不知道（还原的那种连方案真正的结局都丢了），所以不自动改回、不重新下发、也不从现在起另开一段观察，
// 停下标待核实。对象被别处改过、删掉重建过这类看现值就清楚的，照原来的说法记，不用核实

// leftSlack 期满、又顺延完之后再过这么久还没下结论，就是没人看着：主控一直在跑时，顺延完的那一轮一定会下结论
const leftSlack = 5 * time.Minute

// leftWatching 这一段观察搁置太久了没有
func leftWatching(plan *model.ActionPlan, w window, now time.Time) bool {
	_, from := watchSpan(plan, w)
	return now.Sub(from) > time.Duration(plan.WatchSeconds)*time.Second+noDataGrace+leftSlack
}

// leftSince 从 at 那一步（下发、改回去）起搁置太久了没有；不知道时刻的按没有算
func leftSince(at, now time.Time) bool {
	return !at.IsZero() && now.Sub(at) > noDataGrace+leftSlack
}

// rolloutSeen 停之前看到过这次滚动完成（没在等控制器）。没看到过的，之后就分不清哪些 Pod 是滚动建的、判定窗口从哪起
func rolloutSeen(plan *model.ActionPlan, w window) bool {
	return !markerAt(plan, w, model.PlanCodeRolloutDone).IsZero()
}

// targetGone 看现值就清楚的几种没法判：对象不在了、换过了
func targetGone(code string) bool {
	return code == model.PlanCodeTargetMissing || code == model.PlanCodeTargetReplaced
}

// leftReason 搁置太久的方案待核实的原因：上一条指令的结果都不知道的按结果不明，其余按搁置太久
func leftReason(prev prevOutcome) string {
	if reason := unknownOutcome(prev, model.PlanVerifyResultUnknown); reason != "" {
		return reason
	}
	return model.PlanVerifyLeftTooLong
}
