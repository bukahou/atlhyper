package core

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 一轮检测里正在被删除的 Pod：「没就绪」的原因写成正在被删除、附上删除的情况（异常照报）
func TestOnSnapshot_TerminatingPodReason(t *testing.T) {
	m := newMergeEngine(t)
	deadline := m.clock.Add(9 * time.Minute).UTC()
	grace := int64(600)
	m.round(t, &cluster.ClusterSnapshot{
		ClusterID: mergeCluster,
		Nodes:     []cluster.Node{{Summary: cluster.NodeSummary{Name: "n1"}}},
		Pods: []cluster.Pod{{
			Summary:    cluster.PodSummary{Namespace: "data", Name: "db-0", NodeName: "n1", DeletionTimestamp: &deadline, DeletionGracePeriodSeconds: &grace},
			Status:     cluster.PodStatus{Phase: "Running"},
			Containers: []cluster.PodContainerDetail{{Name: "db", State: "running", Ready: false}},
		}},
	})
	var found *aiops.AnomalyResult
	for _, a := range m.anomalyCache[mergeCluster] {
		if a.EntityKey == aiops.EntityKey("data", "pod", "db-0") && a.MetricName == containerAnomalyMetric {
			found = a
		}
	}
	if found == nil {
		t.Fatalf("没检测到容器没就绪：%+v", m.anomalyCache[mergeCluster])
	}
	if !found.IsAnomaly || found.Reason != aiops.ReasonPodTerminating || !strings.Contains(found.Note, "正在被删除") {
		t.Errorf("原因 %q、附注 %q", found.Reason, found.Note)
	}
}
