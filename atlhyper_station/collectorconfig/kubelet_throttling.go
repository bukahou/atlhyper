package collectorconfig

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
)

// 哪个容器被限了 CPU、限了多少：抓本机 kubelet 的 /metrics/cadvisor。kubeletstats 用的 /stats/summary 里没有这几个数。
//
// 这个接口一次给出全部容器的几十种指标（几十个 Pod 的机器约 3 MB、近一万条），没有办法只要其中几个，要整份读完才丢得掉：
// 所以一分钟抓一次。读一次在采集器里最多约 30 毫秒 CPU（估的上限），多占约 10 MiB 内存（抓取要记住哪些是上次就不要的）。

const receiverKubeletThrottling = "prometheus/kubelet_throttling"

const (
	processorThrottlingFilter = "filter/kubelet_throttling"
	processorThrottlingNames  = "transform/kubelet_throttling"
	processorThrottlingGroup  = "groupbyattrs/kubelet_throttling"
)

const kubeletThrottlingInterval = time.Minute

// kubeletThrottlingJob 抓谁由调用的一方填；不核对证书的理由同 kubeletStats
func kubeletThrottlingJob() scrapeJob {
	uncompressed := false
	return scrapeJob{
		JobName:           "kubelet-cadvisor",
		Interval:          shortDuration(kubeletThrottlingInterval),
		Path:              "/metrics/cadvisor",
		EnableCompression: &uncompressed, // 同一台机器上，压了又解只费 CPU
		Scheme:            "https",
		Authorization:     &scrapeAuthorization{CredentialsFile: serviceAccountToken},
		TLS:               &scrapeTLS{InsecureSkipVerify: true},
		MetricRelabel: []relabelRule{
			keepMatching(kubeletNames(query.KubeletThrottlingMetrics), labelMetricName),
			keepMatching(".+", "container"), // Pod 一级的合计与 Pod 的沙箱没有容器名
		},
	}
}

// nameThrottling 换成查询认的名字与单位。命名空间、Pod、容器先写在数据点上，由 groupbyattrs 挪到资源上；
// 数据点上只留这一次运行的编号，别的标签（镜像、cgroup 的路径）用不到
func nameThrottling() transform {
	const runID = `ExtractPatterns(attributes["id"], "(?P<run>[0-9a-f]{64})")["run"]` // id 是 cgroup 的路径，最后一段里是容器的编号
	keys := throttlingResourceKeys()
	kept := append([]string{query.KubeletAttrContainerID}, keys...)
	return transform{ErrorMode: ignoreErrors, Metrics: []statementsGroup{
		{Context: "datapoint", Statements: []string{
			`set(attributes["` + query.KubeletAttrContainerID + `"], ` + runID + `)`,
			`set(attributes["` + query.KubeletAttrNamespace + `"], attributes["namespace"])`,
			`set(attributes["` + query.KubeletAttrPod + `"], attributes["pod"])`,
			`set(attributes["` + query.KubeletAttrContainer + `"], attributes["container"])`,
			`keep_keys(attributes, ["` + strings.Join(kept, `", "`) + `"])`,
		}},
		{Context: "metric", Statements: append(renamed(query.KubeletThrottlingMetrics),
			`scale_metric(1000000000.0, "ns") where name == "`+query.KubeletThrottledTime+`"`, // kubelet 给的是秒
		)},
		{Context: "resource", Statements: []string{`keep_keys(attributes, ["k8s.node.name"])`}}, // 任务名、抓取的地址用不到
	}}
}

func throttlingResourceKeys() []string {
	return []string{query.KubeletAttrNamespace, query.KubeletAttrPod, query.KubeletAttrContainer}
}

// addThrottlingProcessors 从抓到的到能入库的，返回依次经过哪几个处理
func addThrottlingProcessors(c *config) []string {
	c.Processors[processorThrottlingFilter] = keepScraped(query.KubeletThrottlingMetrics)
	c.Processors[processorThrottlingNames] = nameThrottling()
	c.Processors[processorThrottlingGroup] = groupByAttributes{Keys: throttlingResourceKeys()}
	return []string{processorThrottlingFilter, processorThrottlingNames, processorThrottlingGroup}
}

// kubeletNames 这几个指标在 kubelet 那里的名字，写成抓取规则里的「几个之一」
func kubeletNames(metrics []query.RenamedMetric) string {
	var names []string
	for _, metric := range metrics {
		names = append(names, metric.KubeletName)
	}
	return strings.Join(names, "|")
}

// keepScraped 只留这几个指标：抓取自己附带的几个（up、scrape_*）不要；上一次有、这一次没有的序列会补一个标着「没有读数」的点，
// 数值是 0，也不要：入库后会被当成真的是 0
func keepScraped(metrics []query.RenamedMetric) metricFilter {
	var others []string
	for _, metric := range metrics {
		others = append(others, `metric.name != "`+metric.KubeletName+`"`)
	}
	return metricFilter{ErrorMode: ignoreErrors, Conditions: []string{
		strings.Join(others, " and "),
		`datapoint.flags == FLAG_NO_RECORDED_VALUE`,
	}}
}

// renamed 把 kubelet 那里的名字换成入库的
func renamed(metrics []query.RenamedMetric) (statements []string) {
	for _, metric := range metrics {
		statements = append(statements, `set(name, "`+metric.Name+`") where name == "`+metric.KubeletName+`"`)
	}
	return statements
}
