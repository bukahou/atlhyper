package core

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// repeatedServiceKeys 这一轮服务统计与上一次是同一批请求的服务实体（处理快照时标出的 Repeated）
func repeatedServiceKeys(otel *cluster.OTelSnapshot) map[string]bool {
	if otel == nil {
		return nil
	}
	var keys map[string]bool
	for _, row := range otel.APMServices {
		if !row.Repeated {
			continue
		}
		if keys == nil {
			keys = make(map[string]bool)
		}
		keys[aiops.EntityKey(row.Namespace, "service", row.Name)] = true
	}
	return keys
}
