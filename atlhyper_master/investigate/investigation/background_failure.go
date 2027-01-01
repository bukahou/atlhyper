// atlhyper_master_v2/aiops/enricher/background_failure.go
// 后台分析失败时的日志级别：AI 没配是配置状态、节流挡下的是程序自己的限制，都不是故障
package investigation

import (
	"errors"
	"sync/atomic"

	"AtlHyper/atlhyper_master/investigate/ai"
)

const (
	failureLevelError    = "error"     // 真的失败了：照常报错
	failureLevelWarnOnce = "warn_once" // AI 没配：提示一次
	failureLevelSilent   = "silent"    // AI 没配，已经提示过
)

// unconfiguredNotice 记下「AI 没配」是否已经提示过。成功一次后清零，之后再没配会再提示一次
type unconfiguredNotice struct {
	warned atomic.Bool
}

// levelFor 这次失败该用什么级别记日志
func (n *unconfiguredNotice) levelFor(err error) string {
	if !errors.Is(err, ai.ErrRoleNotAssigned) {
		return failureLevelError
	}
	if n.warned.Swap(true) {
		return failureLevelSilent
	}
	return failureLevelWarnOnce
}

// succeeded 后台分析成功了一次
func (n *unconfiguredNotice) succeeded() {
	n.warned.Store(false)
}

// logFailure 后台分析没做成时按原因记日志（按错误类型分，⛔ 不看文字）：冷却时间内刚做完过一次 → INFO；
// 没等到空位（这次没有自动调查）→ WARN；AI 没配只提示一次；别的照常报错
func (bt *backgroundTrigger) logFailure(incidentID string, err error) {
	switch {
	case errors.Is(err, ai.ErrCooldown):
		log.Info("同一起事件刚做完后台分析（冷却时间内），这次自动调查跳过", "incident", incidentID)
		return
	case errors.Is(err, ai.ErrBackgroundBusy):
		log.Warn("同时进行的后台分析已满、没等到空位，这次没有自动调查", "incident", incidentID, "err", err)
		return
	}
	switch bt.unconfigured.levelFor(err) {
	case failureLevelWarnOnce:
		log.Warn("后台分析跳过：AI 未配置（background 角色未分配提供商）。在「AI 设置」里配置后自动恢复，之后不再重复提示",
			"incident", incidentID)
	case failureLevelError:
		log.Error("后台分析失败", "incident", incidentID, "err", err)
	}
}
