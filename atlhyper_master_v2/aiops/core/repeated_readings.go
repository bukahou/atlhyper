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

// withoutRepeatedEvidence 交给状态机的那一份：服务统计是重复读数的服务主体放空位（nil = 主体还在、这一轮没有新证据），
// 状态机对它不推进、不当恢复、也不按对象已删除处理；等下一次读到新请求再判。
// 风险本身照常算、照常给页面（沿用的判定与上一次相同），这里只挡住状态机。原 map 不改
func withoutRepeatedEvidence(subjectRisks map[string]*aiops.SubjectRisk, repeated map[string]bool) map[string]*aiops.SubjectRisk {
	if len(repeated) == 0 {
		return subjectRisks
	}
	out := make(map[string]*aiops.SubjectRisk, len(subjectRisks))
	for key, risk := range subjectRisks {
		if repeated[key] {
			risk = nil
		}
		out[key] = risk
	}
	return out
}
