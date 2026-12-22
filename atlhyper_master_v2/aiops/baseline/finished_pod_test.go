package baseline

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// 正常跑完（Succeeded）的 Pod 不计「在不在运行」「没就绪的容器数」：跑完的容器本来就不在运行、不就绪；
// 失败结束（Failed）、还在跑的照计；重启次数一律照记
func TestExtractPodMetrics_FinishedPods(t *testing.T) {
	cases := []struct {
		name          string
		pod           cluster.Pod
		wantReadiness bool    // 出不出 is_running / not_ready_containers
		wantRunning   float64 // 出点时 is_running 的值
		wantNotReady  float64 // 出点时 not_ready_containers 的值
	}{
		{
			name:          "正常跑完",
			pod:           makePod("sim", "k6-1-x", "Succeeded", 0, makeContainer("k6", "terminated", "Completed", false, 0, "")),
			wantReadiness: false,
		},
		{
			name: "正常跑完的多容器 Pod",
			pod: makePod("sim", "k6-1-x", "Succeeded", 0,
				makeContainer("k6", "terminated", "Completed", false, 0, ""),
				makeContainer("uploader", "terminated", "Completed", false, 0, "")),
			wantReadiness: false,
		},
		{
			name:          "失败结束",
			pod:           makePod("sim", "k6-1-x", "Failed", 0, makeContainer("k6", "terminated", "Error", false, 0, "")),
			wantReadiness: true, wantRunning: 0, wantNotReady: 1,
		},
		{
			name:          "还在跑",
			pod:           makePod("sim", "k6-1-x", "Running", 0, makeContainer("k6", "running", "", true, 0, "")),
			wantReadiness: true, wantRunning: 1, wantNotReady: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			metrics := indexPoints(extractPodMetrics(&cluster.ClusterSnapshot{Pods: []cluster.Pod{tc.pod}}), "sim/pod/k6-1-x")
			assertMetric(t, metrics, "restart_count", 0)
			assertMetric(t, metrics, "max_container_restarts", 0)
			if !tc.wantReadiness {
				for _, name := range []string{"is_running", "not_ready_containers"} {
					if v, ok := metrics[name]; ok {
						t.Errorf("正常跑完的 Pod 不该出 %s（实际 %v）", name, v)
					}
				}
				return
			}
			assertMetric(t, metrics, "is_running", tc.wantRunning)
			assertMetric(t, metrics, "not_ready_containers", tc.wantNotReady)
		})
	}
}

// 容器出问题同样不看正常跑完的 Pod：Job 的容器中途 OOM、原地重启后跑完（restartPolicy=OnFailure），
// 上一次终止的原因一直留着 OOMKilled，Pod 留在历史里多久就会被当成 OOM 多久；还在跑、刚 OOM 后重启回来的照判（对照）
func TestExtractDeterministic_FinishedPodNoContainerAnomaly(t *testing.T) {
	oomThenDone := makeContainer("k6", "terminated", "Completed", false, 1, "OOMKilled")
	oomJustNow := makeContainerWithTime("k6", "running", "", true, 1, "OOMKilled", time.Now().Add(-time.Minute).Format(time.RFC3339))
	cases := []struct {
		name       string
		phase      string
		container  cluster.PodContainerDetail
		wantReason string // 空 = 不该有容器异常
	}{
		{"正常跑完", "Succeeded", oomThenDone, ""},
		{"还没结束", "Running", oomJustNow, "OOMKilled"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{makePod("sim", "k6-1-x", tc.phase, 1, tc.container)}}
			got := findResult(ExtractDeterministicAnomalies(snap), "sim/pod/k6-1-x", "container_anomaly")
			switch {
			case tc.wantReason == "" && got != nil:
				t.Errorf("正常跑完的 Pod 不该有容器异常，实际 %q", got.Detail)
			case tc.wantReason != "" && (got == nil || got.Reason != tc.wantReason || got.Detail != "容器 k6: 内存超限被终止"):
				t.Errorf("应判容器 %s，实际 %+v", tc.wantReason, got)
			}
		})
	}
}
