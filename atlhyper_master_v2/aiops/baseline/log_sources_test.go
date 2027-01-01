package baseline

import (
	"reflect"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 只取按服务的错误日志条数判成异常的：集群级的、别的指标、没判成异常的都不算
func TestElevatedLogServices(t *testing.T) {
	results := []*aiops.AnomalyResult{
		{EntityKey: "shop/service/checkout", MetricName: LogErrorMetric, IsAnomaly: true},
		{EntityKey: "shop/service/checkout", MetricName: LogErrorMetric, IsAnomaly: true},
		{EntityKey: "shop/service/gateway", MetricName: LogErrorMetric, IsAnomaly: false},
		{EntityKey: "shop/service/web", MetricName: "apm_error_rate", IsAnomaly: true},
		{EntityKey: "_cluster/logs/global", MetricName: LogErrorMetric, IsAnomaly: true},
		{EntityKey: "_cluster/service/cron-runner", MetricName: LogErrorMetric, IsAnomaly: true, AbsoluteBreach: true},
		nil,
	}
	want := []string{"_cluster/service/cron-runner", "shop/service/checkout"}
	if got := ElevatedLogServices(results); !reflect.DeepEqual(got, want) {
		t.Errorf("ElevatedLogServices = %v, want %v", got, want)
	}
	if got := ElevatedLogServices(nil); len(got) != 0 {
		t.Errorf("没有结果时为空: %v", got)
	}
}
