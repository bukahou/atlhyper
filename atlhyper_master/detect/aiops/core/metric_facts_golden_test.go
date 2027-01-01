package core

import (
	"flag"
	"fmt"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/aiops/risk"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/goldenfile"
)

var updateMetricFacts = flag.Bool("update-metric-facts", false, "按现在的代码重写 testdata/metric_facts.golden")

// factMetrics 检测、底层检查、持续变差各处会给出的指标名
var factMetrics = []string{
	// 服务
	"apm_error_rate", "apm_p99_latency", "apm_rps", "apm_high_error_rate", "apm_high_p99_latency",
	"sustained_error_rate", "sustained_latency", "sustained_request_drop", "sustained_error_logs",
	"runtime_goroutines", "runtime_heap_bytes", "db_pool_saturated",
	// 日志
	"log_error_count", "log_warn_count", "log_error_spike",
	// Pod 与工作负载
	"restart_count", "max_container_restarts", "is_running", "not_ready_containers", "container_anomaly", "critical_event",
	"deployment_impact", "no_pods", "rollout_stuck", "memory_filling", "job_failed",
	// 节点
	"cpu_usage", "memory_usage", "disk_usage", "psi_cpu", "psi_memory", "psi_io", "memory_pressure", "disk_pressure", "pid_pressure", "node_down",
	// 入口
	"error_rate", "avg_latency",
	// 集群底层
	"platform_pod_network", "platform_disk_write", "platform_etcd", "platform_datastore", "platform_dns",
}

// otherNames 没登记的名字：库里的旧记录、告警条件的指标键、按名字猜类别的每一种写法
var otherNames = []string{
	"", "something_new", "request_rate", "Apm_error_rate", "runtime_threads", "db_pool_waiting", "io_pressure", "log_error_ratio", "log_fatal_count",
	"grpc_latency_p50", "http_error_rate_5xx", "swap_usage", "psi_irq",
	"service.error_rate", "service.p95", "service.rps", "pod.memory_limit_pct", "node.temperature", "probe.consecutive_failures",
}

// factEntityTypes 主体与成员的类型；endpoint 是没有登记权重的那一种
var factEntityTypes = []string{"service", "pod", "node", "job", "cronjob", "ingress", "logs", "endpoint"}

// 每项指标在各处给出的结果与对照文件逐行相同：来自哪一路、哪一类、叫法、现在的数怎么写、σ 的下限、往哪边才算坏、固定的那条线、在各种实体上怎么算风险
func TestMetricFacts_SameAsRecorded(t *testing.T) {
	var b strings.Builder
	b.WriteString("# 登记过的\n")
	for _, name := range factMetrics {
		b.WriteString(metricFacts(name))
	}
	b.WriteString("\n# 没登记的\n")
	for _, name := range otherNames {
		b.WriteString(metricFacts(name))
	}
	goldenfile.Check(t, "testdata/metric_facts.golden", b.String(), *updateMetricFacts, "go test . -run TestMetricFacts_SameAsRecorded -update-metric-facts")
}

func metricFacts(name string) string {
	var b strings.Builder
	line := func(title, format string, args ...any) {
		fmt.Fprintf(&b, "  %s: %s\n", title, fmt.Sprintf(format, args...))
	}
	fmt.Fprintf(&b, "\n%q\n", name)
	line("来自", "%q", aiops.SourceOfMetric(name))
	line("类别", "%s", incident.SignalOf(name))
	line("叫法", "%s", aiops.MetricLabel(name))
	line("有原文的写法", "%s", aiops.DescribeAnomaly(&aiops.AnomalyResult{MetricName: name, Detail: "原文"}))
	line("没有原文的写法", "%s", aiops.DescribeAnomaly(&aiops.AnomalyResult{MetricName: name, CurrentValue: 8, Baseline: 2, Deviation: 3.5}))
	line("现在的数", "%s", levelFact(name))
	line("σ 的下限", "平时 -3/0/0.01/6/400 时 %v/%v/%v/%v/%v", aiops.UsualSigma(name, -3, 0), aiops.UsualSigma(name, 0, 0),
		aiops.UsualSigma(name, 0.01, 0), aiops.UsualSigma(name, 6, 0), aiops.UsualSigma(name, 400, 0))
	line("只有高才算坏", "%v；平时 400、现在 0 算异常 %v", aiops.OnlyHigherIsWorse(name), lowIsAnomaly(name))
	line("固定的线", "%s", fixedLine(name))
	line("算风险", "%s", riskFact(name))
	return b.String()
}

// levelFact 读数 0.5、平时 0.25 时写出来的数
func levelFact(name string) string {
	level := aiops.LevelOf(&aiops.AnomalyResult{MetricName: name, CurrentValue: 0.5, Baseline: 0.25})
	switch {
	case level == nil:
		return "写不出"
	case level.Usual == nil:
		return fmt.Sprintf("%s %v，平时不写", level.Unit, level.Now)
	}
	return fmt.Sprintf("%s %v，平时 %v", level.Unit, level.Now, *level.Usual)
}

// lowIsAnomaly 平时 400、学够了之后来一个 0
func lowIsAnomaly(name string) bool {
	_, r := baseline.Detect(&aiops.BaselineState{MetricName: name, EMA: 400, Count: 1000}, 0, 1000)
	return r.IsAnomaly
}

// fixedLine 还在学的时候一直给很大的数：检测按固定的线报出来时，结果里的基线就是那条线
func fixedLine(name string) string {
	st := &aiops.BaselineState{MetricName: name}
	for i := int64(1); i <= 5; i++ {
		if _, r := baseline.Detect(st, 1e6, 1000+i*30); r != nil {
			return fmt.Sprint(r.Baseline)
		}
	}
	return "没有"
}

// riskFact 在每种实体上的权重与通道，后面括号里是算出来的局部风险：一条满分的 / 一百条 0.01 分的（走统计的是权重之和，走确定性的看最高那条）。
// 没登记权重的写缺省的那一组
func riskFact(name string) string {
	config := risk.DefaultRiskConfig()
	channels := []string{"统计", "确定性", "两个都走"}
	groups := map[string][]string{}
	var order []string
	for _, typ := range factEntityTypes {
		weight, channel := 0.1, channels[0]
		if mc, ok := config.GetMetricConfigs(typ)[name]; ok {
			weight, channel = mc.Weight, channels[mc.Channel]
		}
		key := "shop/" + typ + "/checkout"
		local := func(n int, score float64) float64 {
			results := make([]*aiops.AnomalyResult, n)
			for i := range results {
				results[i] = &aiops.AnomalyResult{EntityKey: key, MetricName: name, Score: score, IsAnomaly: true}
			}
			return risk.ComputeLocalRisks(results, config)[key]
		}
		fact := fmt.Sprintf("%v %s（%.4f / %.4f）", weight, channel, local(1, 1), local(100, 0.01))
		if groups[fact] == nil {
			order = append(order, fact)
		}
		groups[fact] = append(groups[fact], typ)
	}
	out := make([]string, len(order))
	for i, fact := range order {
		out[i] = strings.Join(groups[fact], "、") + " " + fact
	}
	return strings.Join(out, "；")
}
