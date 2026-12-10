package aiops

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// 确定性异常：有 Detail 时用「类别: Detail」，人一眼能看出触发源
func TestDescribeAnomaly_DeterministicUsesDetail(t *testing.T) {
	got := DescribeAnomaly(&AnomalyResult{MetricName: "critical_event", Detail: "Unhealthy: Readiness probe failed"})
	if got != "K8s 事件 Unhealthy: Readiness probe failed" {
		t.Errorf("got %q", got)
	}
	got = DescribeAnomaly(&AnomalyResult{MetricName: "some_new_metric", Detail: "x"})
	if got != "some_new_metric: x" {
		t.Errorf("未登记的指标应回退为指标名，got %q", got)
	}
}

// 统计异常：无 Detail，由当前值 / 基线 / 偏离 σ 渲染
func TestDescribeAnomaly_StatisticalRendersValues(t *testing.T) {
	got := DescribeAnomaly(&AnomalyResult{MetricName: "cpu_usage", CurrentValue: 92.14, Baseline: 41.3, Deviation: 4.21})
	for _, want := range []string{"CPU 使用率", "当前 92.14", "基线 41.30", "偏离 4.2σ"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q 应含 %q", got, want)
		}
	}
	// 偏离封顶（先验方差为 0）不写成天文数字
	got = DescribeAnomaly(&AnomalyResult{MetricName: "restart_count", CurrentValue: 6, Baseline: 5, Deviation: MaxDeviation})
	if !strings.Contains(got, "从未波动") {
		t.Errorf("封顶偏离应写成「从未波动」，got %q", got)
	}
}

// 附注（如 Pod 正在被删除）接在原文后面：确定性与统计异常都一样，数值照写
func TestDescribeAnomaly_Note(t *testing.T) {
	got := DescribeAnomaly(&AnomalyResult{MetricName: "not_ready_containers", CurrentValue: 1, Baseline: 0, Deviation: 3, Note: "Pod 正在被删除"})
	if !strings.Contains(got, "当前 1.00") || !strings.HasSuffix(got, "；Pod 正在被删除") {
		t.Errorf("统计异常：%q", got)
	}
	got = DescribeAnomaly(&AnomalyResult{MetricName: "container_anomaly", Detail: "容器 db: NotReady", Note: "Pod 正在被删除"})
	if got != "容器异常: 容器 db: NotReady；Pod 正在被删除" {
		t.Errorf("确定性异常：%q", got)
	}
}

// 正在被删除的写法：发起删除的时刻、宽限多久、什么时候到期（都是 UTC）
func TestDescribePodDeletion(t *testing.T) {
	deadline := time.Date(2026, 12, 9, 6, 7, 53, 0, time.UTC)
	got := DescribePodDeletion(cluster.PodDeletion{RequestedAt: deadline.Add(-10 * time.Minute), GraceSeconds: 600, Deadline: deadline})
	want := "Pod 正在被删除（自 2026-12-09T05:57:53Z 起，宽限 600 秒，到 2026-12-09T06:07:53Z 仍未结束会被强制结束）"
	if got != want {
		t.Errorf("got %q，want %q", got, want)
	}
	if got := DescribePodDeletion(cluster.PodDeletion{RequestedAt: deadline, Deadline: deadline}); got != "Pod 正在被删除（自 2026-12-09T06:07:53Z 起，没有宽限期）" {
		t.Errorf("没有宽限：%q", got)
	}
}

// 给人（与模型）读的说法：对象写成「类型 名字」，指标、关系、等级都不出代码名
func TestDisplayNames(t *testing.T) {
	cases := map[string]string{
		DescribeEntity("_cluster/node/desk-zero"):         "节点 desk-zero",
		DescribeEntity("atlhyper-dev/pod/plan-sandbox-1"): "Pod atlhyper-dev/plan-sandbox-1",
		DescribeEntity("shop/service/checkout"):           "服务 shop/checkout",
		DescribeEntity("shop/ingress/checkout"):           "入口 shop/checkout",
		DescribeEntity("odd-key"):                         "odd-key",
		DescribeEntity("batch/job/nightly"):               "Job batch/nightly",
		DescribeEntity("batch/cronjob/nightly"):           "CronJob batch/nightly",
		MetricLabel("container_anomaly"):                  "容器异常",
		MetricLabel("apm_p99_latency"):                    "P99 延迟（毫秒）",
		MetricLabel("brand_new"):                          "brand_new",
		EdgeLabel("runs_on"):                              "运行在",
		RiskLevelLabel("critical"):                        "严重",
		DirectionLabel("upstream"):                        "上游",
	}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	// 每个打分用的指标都有说法（新加指标忘了配说法时这里会报）
	for _, name := range []string{"cpu_usage", "memory_usage", "disk_usage", "psi_cpu", "psi_memory", "psi_io", "error_rate", "avg_latency", "request_rate",
		"apm_error_rate", "apm_p99_latency", "apm_rps", "log_error_count", "log_warn_count", "restart_count", "is_running", "not_ready_containers", "max_container_restarts"} {
		if MetricLabel(name) == name {
			t.Errorf("指标 %s 没有说法", name)
		}
	}
}
