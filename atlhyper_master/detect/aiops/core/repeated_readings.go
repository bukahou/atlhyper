package core

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// repeatedServiceKeys 这一轮服务统计不是新证据的服务实体（aiops.ServiceStatsNotNew：同一批请求，或这一路是沿用的）
func repeatedServiceKeys(otel *cluster.OTelSnapshot) map[string]bool {
	if otel == nil {
		return nil
	}
	var keys map[string]bool
	for _, row := range otel.APMServices {
		if !aiops.ServiceStatsNotNew(otel, row) {
			continue
		}
		if keys == nil {
			keys = make(map[string]bool)
		}
		keys[aiops.ServiceKey(row.Namespace, row.Name, row.Environment)] = true
	}
	return keys
}

// slowNotNewKeys 这一轮 P99 超线、但没有新的慢请求的服务实体（aiops.SlowServiceNotNew）
func slowNotNewKeys(otel *cluster.OTelSnapshot) map[string]bool {
	if otel == nil {
		return nil
	}
	var keys map[string]bool
	for _, row := range otel.APMServices {
		if !aiops.SlowServiceNotNew(row) {
			continue
		}
		if keys == nil {
			keys = make(map[string]bool)
		}
		keys[aiops.ServiceKey(row.Namespace, row.Name, row.Environment)] = true
	}
	return keys
}
