package baseline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

func terminatingPod(namespace, name string, deadline time.Time, grace int64, containers ...cluster.PodContainerDetail) cluster.Pod {
	p := makePod(namespace, name, "Running", 0, containers...)
	p.Summary.DeletionTimestamp, p.Summary.DeletionGracePeriodSeconds = &deadline, &grace
	return p
}

// 正在被删除的 Pod：「没就绪 / 不在运行」类的异常原因写成正在被删除，其余原因照旧；这个 Pod 的异常都附上删除的情况。
// 事件照开（异常与分数不动），只是原因写对
func TestMarkPodDeletion(t *testing.T) {
	deadline := time.Date(2026, 12, 9, 6, 7, 53, 0, time.UTC)
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		terminatingPod("data", "db-0", deadline, 600, makeContainer("db", "running", "", false, 0, "")),
		terminatingPod("data", "db-1", deadline, 600, makeContainer("db", "waiting", "CrashLoopBackOff", false, 3, "Error")),
		makePod("data", "db-2", "Running", 0, makeContainer("db", "running", "", false, 0, "")),
	}}
	db0, db1, db2 := aiops.EntityKey("data", "pod", "db-0"), aiops.EntityKey("data", "pod", "db-1"), aiops.EntityKey("data", "pod", "db-2")
	notReady := &aiops.AnomalyResult{EntityKey: db0, MetricName: "not_ready_containers", CurrentValue: 1, Score: 0.8, IsAnomaly: true}
	notRunning := &aiops.AnomalyResult{EntityKey: db0, MetricName: "is_running", Score: 0.7, IsAnomaly: true}
	containerNotReady := &aiops.AnomalyResult{EntityKey: db0, MetricName: "container_anomaly", Score: 0.6, IsAnomaly: true, Detail: "容器 db: NotReady", Reason: "NotReady"}
	crashLoop := &aiops.AnomalyResult{EntityKey: db1, MetricName: "container_anomaly", Score: 0.9, IsAnomaly: true, Detail: "容器 db: CrashLoopBackOff", Reason: "CrashLoopBackOff"}
	quiet := &aiops.AnomalyResult{EntityKey: db0, MetricName: "cpu_usage", IsAnomaly: false}
	other := &aiops.AnomalyResult{EntityKey: db2, MetricName: "not_ready_containers", Score: 0.8, IsAnomaly: true}

	MarkPodDeletion([]*aiops.AnomalyResult{notReady, notRunning, containerNotReady, crashLoop, quiet, other}, snap)

	for name, a := range map[string]*aiops.AnomalyResult{"没就绪": notReady, "不在运行": notRunning, "容器没就绪": containerNotReady} {
		if a.Reason != aiops.ReasonPodTerminating {
			t.Errorf("%s：原因 %q", name, a.Reason)
		}
	}
	if crashLoop.Reason != "CrashLoopBackOff" {
		t.Errorf("别的原因照旧：%q", crashLoop.Reason)
	}
	for name, a := range map[string]*aiops.AnomalyResult{"没就绪": notReady, "反复被终止": crashLoop} {
		if !strings.Contains(a.Note, "正在被删除") || !strings.Contains(a.Note, "2026-12-09T05:57:53Z") || !strings.Contains(a.Note, "600 秒") {
			t.Errorf("%s：附注 %q（要写发起删除的时刻与宽限）", name, a.Note)
		}
	}
	if notReady.Score != 0.8 || !notReady.IsAnomaly {
		t.Errorf("分数与是否异常不动：%+v", notReady)
	}
	if quiet.Reason != "" || quiet.Note != "" {
		t.Errorf("不是异常的不动：%+v", quiet)
	}
	if other.Reason != "" || other.Note != "" {
		t.Errorf("没在删除的 Pod 不动：%+v", other)
	}

	// 没有快照或没有正在删除的 Pod：什么都不动
	MarkPodDeletion([]*aiops.AnomalyResult{other}, nil)
	if other.Reason != "" || other.Note != "" {
		t.Errorf("没有快照：%+v", other)
	}
}

// 容器异常单独给原因码，Detail 里写成话（给人与模型看，不露原码）；下游取原因码只认 Reason
func TestExtractContainerAnomalies_ReasonCode(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		makePod("data", "db-0", "Running", 3, makeContainer("db", "waiting", "CrashLoopBackOff", false, 3, "Error")),
	}}
	got := extractContainerAnomalies(snap, time.Now().Unix(), nil)
	if len(got) != 1 || got[0].Reason != "CrashLoopBackOff" || got[0].Detail != "容器 db: 反复被终止" {
		t.Fatalf("got %+v", got)
	}
}
