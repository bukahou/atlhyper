// atlhyper_master_v2/aiops/core/serving.go
// 工作负载主体这一轮的副本数：严重度封顶按它判（aiops.SubjectRisk.Severity）
package core

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/cluster"
)

// attachServing 给工作负载主体挂上这一轮真采到的副本数；这一类沿用上一轮或没采到、快照里没有这个对象的不挂（不封顶）
func attachServing(subjectRisks map[string]*aiops.SubjectRisk, snap *cluster.ClusterSnapshot) {
	for key, sr := range subjectRisks {
		if sr == nil {
			continue
		}
		if replicas, ok := aiops.FreshWorkloadReplicas(key, snap); ok {
			sr.Serving = &replicas
		}
	}
}
