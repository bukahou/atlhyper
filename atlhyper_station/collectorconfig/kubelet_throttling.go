package collectorconfig

import (
	"strings"
	"time"

	"AtlHyper/common/metricnames"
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
		Authorization:     &scrapeAuthorization{CredentialsFile: ServiceAccountToken},
		TLS:               &scrapeTLS{InsecureSkipVerify: true},
		MetricRelabel: []relabelRule{
			keepMatching(anyOf(kubeletNames(metricnames.KubeletThrottlingMetrics)), labelMetricName),
			keepMatching(".+", "container"), // Pod 一级的合计与 Pod 的沙箱没有容器名
		},
	}
}

// nameThrottling 换成查询认的名字与单位。命名空间、Pod、容器先写在数据点上，由 groupbyattrs 挪到资源上；
// 数据点上只留这一次运行的编号，别的标签（镜像、cgroup 的路径）用不到
func nameThrottling() transform {
	const runID = `ExtractPatterns(attributes["id"], "(?P<run>[0-9a-f]{64})")["run"]` // id 是 cgroup 的路径，最后一段里是容器的编号
	keys := throttlingResourceKeys()
	kept := append([]string{metricnames.KubeletAttrContainerID}, keys...)
	return transform{ErrorMode: ignoreErrors, Metrics: []statementsGroup{
		{Context: "datapoint", Statements: []string{
			`set(attributes["` + metricnames.KubeletAttrContainerID + `"], ` + runID + `)`,
			`set(attributes["` + metricnames.KubeletAttrNamespace + `"], attributes["namespace"])`,
			`set(attributes["` + metricnames.KubeletAttrPod + `"], attributes["pod"])`,
			`set(attributes["` + metricnames.KubeletAttrContainer + `"], attributes["container"])`,
			`keep_keys(attributes, ["` + strings.Join(kept, `", "`) + `"])`,
		}},
		{Context: "metric", Statements: append(renamed(metricnames.KubeletThrottlingMetrics),
			`scale_metric(1000000000.0, "ns") where name == "`+metricnames.KubeletThrottledTime+`"`, // kubelet 给的是秒
		)},
		{Context: "resource", Statements: []string{dropScrapeIdentity}},
	}}
}

func throttlingResourceKeys() []string {
	return []string{metricnames.KubeletAttrNamespace, metricnames.KubeletAttrPod, metricnames.KubeletAttrContainer}
}

// addThrottlingProcessors 从抓到的到能入库的，返回依次经过哪几个处理
func addThrottlingProcessors(c *config) []string {
	c.Processors[processorThrottlingFilter] = keepScraped(kubeletNames(metricnames.KubeletThrottlingMetrics))
	c.Processors[processorThrottlingNames] = nameThrottling()
	c.Processors[processorThrottlingGroup] = groupByAttributes{Keys: throttlingResourceKeys()}
	return []string{processorThrottlingFilter, processorThrottlingNames, processorThrottlingGroup}
}

// kubeletNames 这几个指标在 kubelet 那里的名字
func kubeletNames(metrics []metricnames.RenamedMetric) (names []string) {
	for _, metric := range metrics {
		names = append(names, metric.KubeletName)
	}
	return names
}

// renamed 把 kubelet 那里的名字换成入库的
func renamed(metrics []metricnames.RenamedMetric) (statements []string) {
	for _, metric := range metrics {
		statements = append(statements, `set(name, "`+metric.Name+`") where name == "`+metric.KubeletName+`"`)
	}
	return statements
}
