package statemachine

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// ClearedRule 进行中的事件怎样进入恢复观察：风险低于 below（0–1）并保持 hold（写给人与模型看的说明从这里取）
func ClearedRule(state aiops.EntityState) (below float64, hold time.Duration) {
	if state == aiops.StateIncident {
		return riskCleared, incidentClearedHold
	}
	return riskCleared, warningClearedHold
}
