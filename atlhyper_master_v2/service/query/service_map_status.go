// atlhyper_master_v2/service/query/service_map_status.go
// 依赖图上入口与数据库方块的状态
package query

import (
	"AtlHyper/atlhyper_master_v2/callgraph"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
)

// entryStatus 入口按 SLO 目标判出的状态（sloview.EntryJudge）→ 界面状态
func entryStatus(sloStatus string) model.ViewStatus {
	switch model_v3.HealthStatus(sloStatus) {
	case model_v3.HealthStatusCritical:
		return model.ViewStatus{Tone: model.ToneCrit, Code: model.EntryErrorsOverTarget}
	case model_v3.HealthStatusWarning:
		return model.ViewStatus{Tone: model.ToneWarn, Code: model.EntrySlowOverTarget}
	case model_v3.HealthStatusHealthy:
		return model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}
	}
	return model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}
}

// databaseStatus 数据库方块的状态：成功率不够好、对它的调用又失败够多（model.CallFailing，与线同一个判断）才算有问题
func databaseStatus(n apm.TopologyNode, calls []callgraph.Edge) model.ViewStatus {
	var failures int64
	for _, e := range calls {
		if e.Target == n.Id {
			failures += e.Failures()
		}
	}
	st := healthStatus(n.Status)
	if st.Code == model.ServiceFailing && !model.CallFailing(failures, 1-n.SuccessRate) {
		return model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}
	}
	return st
}

// healthStatus 拓扑里数据库节点的健康（Agent 按成功率给）→ 界面状态
func healthStatus(h model_v3.HealthStatus) model.ViewStatus {
	switch h {
	case model_v3.HealthStatusCritical:
		return model.ViewStatus{Tone: model.ToneCrit, Code: model.ServiceFailing}
	case model_v3.HealthStatusWarning:
		return model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceFailing}
	case model_v3.HealthStatusHealthy:
		return model.ViewStatus{Tone: model.ToneOK, Code: model.ServiceOK}
	}
	return model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}
}
