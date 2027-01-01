// atlhyper_master_v2/aiops/enricher/auto_gate.go
// 「只看」档不自动调模型：自动摘要、自动调查（开立 / 升级 / 严重度升档 / 重启后接着定 / 组员加入后的重查）在调模型之前都问档位服务。
// 能不能调由档位服务按 model.HandlingAt 定（只在那一处）；人发起的（提问、点调查）不经这里
package investigation

import (
	"context"
)

// AutoModelGate 现在这一档 AtlHyper 能不能自己调模型（actions.AutonomyService 满足）
type AutoModelGate interface {
	AutoModelCallsAllowed(ctx context.Context) (bool, error)
}

// SetAutoModelGate 接上档位：0 档时一切自动的模型调用都不发
func (e *Enricher) SetAutoModelGate(g AutoModelGate) { e.autoGate = g }

// autoModelAllowed 这次自动调用能不能发。没接档位（测试里按零值拼的）时照旧；读不到档位时不发（费用承诺按保守的一边）
func (e *Enricher) autoModelAllowed(ctx context.Context, incidentID string) bool {
	if e.autoGate == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	ok, err := e.autoGate.AutoModelCallsAllowed(ctx)
	if err != nil {
		log.Warn("读档位失败，这次不自动调模型", "incident", incidentID, "err", err)
		return false
	}
	if !ok {
		log.Info("只看档：不自动调模型", "incident", incidentID)
	}
	return ok
}
