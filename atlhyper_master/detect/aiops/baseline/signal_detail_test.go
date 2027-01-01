// 确定性异常的 Detail：时间线与 AI 上下文靠它说清「是什么触发的」
package baseline

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// 同一 Pod 多条 critical event → 取最近一条，Detail 含 reason 与 message
func TestExtractEventAnomalies_DetailUsesLatestEvent(t *testing.T) {
	now := time.Now()
	older := makeEvent("Warning", "BackOff", "Pod", "default", "p", now.Add(-4*time.Minute))
	older.Message = "Back-off restarting failed container"
	newer := makeEvent("Warning", "Failed", "Pod", "default", "p", now.Add(-1*time.Minute))
	newer.Message = "Failed to pull image: " + strings.Repeat("x", 300)
	snap := &cluster.ClusterSnapshot{
		Pods:   []cluster.Pod{makePod("default", "p", "Pending", 0, makeContainer("app", "waiting", "ImagePullBackOff", false, 0, ""))},
		Events: []cluster.Event{older, newer},
	}

	r := findResult(extractEventAnomalies(snap, now.Unix()), "default/pod/p", "critical_event")
	if r == nil {
		t.Fatal("应生成 critical_event")
	}
	if r.Reason != "Failed" {
		t.Errorf("K8s 事件要带上原因码，实际 %q", r.Reason)
	}
	if !strings.HasPrefix(r.Detail, "Failed: Failed to pull image: ") {
		t.Errorf("应取最近一条事件，Detail = %q", r.Detail)
	}
	if n := len([]rune(r.Detail)); n > 160+len("Failed: ")+1 {
		t.Errorf("message 应截断，Detail 长 %d", n)
	}
}

func TestExtractContainerAnomalies_DetailNamesContainer(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		makePod("default", "p", "Running", 3,
			makeContainer("sidecar", "running", "", true, 0, ""),
			makeContainer("app", "waiting", "CrashLoopBackOff", false, 3, ""),
		),
	}}
	r := findResult(extractContainerAnomalies(snap, time.Now().Unix(), nil), "default/pod/p", "container_anomaly")
	if r == nil || r.Detail != "容器 app: 反复被终止" {
		t.Errorf("Detail 应指明最严重的容器，原因写成话，got %+v", r)
	}
}

func TestExtractDeploymentImpact_DetailNamesDeployment(t *testing.T) {
	snap := &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{makeDeployment("default", "web", 4, 1)},
		ReplicaSets: []cluster.ReplicaSet{makeReplicaSet("default", "web-rs", "web")},
		Pods: []cluster.Pod{
			makePodWithOwner("default", "web-1", "Running", 5, "ReplicaSet", "web-rs",
				makeContainer("app", "waiting", "CrashLoopBackOff", false, 5, "")),
		},
	}
	r := findResult(extractDeploymentImpact(snap, time.Now().Unix()), "default/pod/web-1", "deployment_impact")
	if r == nil || r.Detail != "Deployment default/web 不可用 75%" {
		t.Errorf("got %+v", r)
	}
	if !strings.Contains(r.Detail, "不可用 "+r.Reason+"%") || r.Reason == "" {
		t.Errorf("工作负载不可用要带上不可用的百分比，实际 %q（%s）", r.Reason, r.Detail)
	}
}

func TestExtractNodePressure_Detail(t *testing.T) {
	node := cluster.Node{Metrics: &cluster.NodeResourceUsage{}}
	node.Summary.Name = "n1"
	node.Metrics.Pressure.MemoryPressure = true
	snap := &cluster.ClusterSnapshot{Nodes: []cluster.Node{node}}
	r := findResult(extractNodePressure(snap, time.Now().Unix()), "_cluster/node/n1", "memory_pressure")
	if r == nil || r.Detail != "Node condition MemoryPressure=True" {
		t.Errorf("got %+v", r)
	}
}

func TestExtractOTelDeterministic_Detail(t *testing.T) {
	otel := &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Name: "api", Namespace: "default", SuccessRate: 0.8, P99Ms: 6200}},
	}
	results := ExtractOTelDeterministicAnomalies(otel)
	if r := findResult(results, "default/service/api", "apm_high_error_rate"); r == nil || r.Detail != "错误率 20.0%" {
		t.Errorf("error rate detail: %+v", r)
	}
	if r := findResult(results, "default/service/api", "apm_high_p99_latency"); r == nil || r.Detail != "P99 6200ms" {
		t.Errorf("p99 detail: %+v", r)
	}
}

// 运行中、刚崩溃过又重启回来（RecentCrash）与没就绪（NotReady）：Detail 里写成话，不露原码
func TestExtractContainerAnomalies_DetailWordsForDetectorCodes(t *testing.T) {
	recent := makeContainerWithTime("app", "running", "", true, 2, "Error", time.Now().Add(-time.Minute).Format(time.RFC3339))
	notReady := makeContainer("app", "running", "", false, 0, "")
	for code, c := range map[string]cluster.PodContainerDetail{"RecentCrash": recent, "NotReady": notReady} {
		snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{makePod("default", "p", "Running", 1, c)}}
		r := findResult(extractContainerAnomalies(snap, time.Now().Unix(), nil), "default/pod/p", "container_anomaly")
		if r == nil || r.Reason != code || strings.Contains(r.Detail, code) || r.Detail != "容器 app: "+aiops.ReasonWords(aiops.SignalContainerCrash, code) {
			t.Errorf("%s：%+v", code, r)
		}
	}
}

// 给模型的原文（ModelDetail）：K8s 原因名原样、自己的码「说法（原码）」；给人的 Detail 不变（阳性对照）
func TestExtractContainerAnomalies_ModelDetailKeepsK8sNames(t *testing.T) {
	recent := makeContainerWithTime("app", "running", "", true, 2, "Error", time.Now().Add(-time.Minute).Format(time.RFC3339))
	oom := makeContainerWithTime("app", "running", "", true, 2, "OOMKilled", time.Now().Add(-time.Minute).Format(time.RFC3339))
	notReady := makeContainer("app", "running", "", false, 0, "")
	crashLoop := makeContainer("app", "waiting", "CrashLoopBackOff", false, 3, "")
	for _, c := range []struct {
		code, model, human string
		container          cluster.PodContainerDetail
	}{
		{"RecentCrash", "容器 app: 刚崩溃过，已重启（RecentCrash）", "容器 app: 刚崩溃过，已重启", recent},
		{"NotReady", "容器 app: 没就绪（NotReady）", "容器 app: 没就绪", notReady},
		{"OOMKilled", "容器 app: OOMKilled", "容器 app: 内存超限被终止", oom},
		{"CrashLoopBackOff", "容器 app: CrashLoopBackOff", "容器 app: 反复被终止", crashLoop},
	} {
		snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{makePod("default", "p", "Running", 1, c.container)}}
		r := findResult(extractContainerAnomalies(snap, time.Now().Unix(), nil), "default/pod/p", "container_anomaly")
		if r == nil || r.Reason != c.code || r.ModelDetail != c.model || r.Detail != c.human {
			t.Errorf("%s：%+v", c.code, r)
		}
	}
}
