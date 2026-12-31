package collectorconfig

import (
	"net"
	"strconv"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
)

// 采集器抓自己：收不下、写不进库的有多少，等着写的排了多长。要的是哪几个由查询那一端给（CollectorIntakeMetrics）。
//
// 这几个数和别的指标写进同一个库：库写不进去的那段时间里页面上看不到它，靠「数据有多新」说数据停在什么时候；恢复之后补上，就说得出丢了多少。

const (
	receiverSelf        = "prometheus/self"
	processorSelfFilter = "filter/self"
	processorSelfNames  = "transform/self"
)

const selfInterval = time.Minute

// selfMetricsPort 采集器自己的指标
const selfMetricsPort = 8888

func addSelf(c *config, ports ...int) {
	names := query.CollectorIntakeMetrics()
	var targets []string
	for _, port := range ports {
		targets = append(targets, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	}
	c.Receivers[receiverSelf] = scrape(scrapeJob{
		JobName:       "collector-self",
		Interval:      shortDuration(selfInterval),
		Static:        []staticTarget{{Targets: targets}},
		MetricRelabel: []relabelRule{keepMatching(anyOf(names), labelMetricName)},
	})
	c.Processors[processorSelfFilter] = keepScraped(names)
	c.Processors[processorSelfNames] = transform{ErrorMode: ignoreErrors, Metrics: []statementsGroup{
		{Context: "resource", Statements: []string{dropScrapeIdentity}}, // 留着任务名的话它会被当成一个应用
	}}
	c.Service.Pipelines["metrics/self"] = pipeline{
		Receivers:  []string{receiverSelf},
		Processors: []string{processorMemory, processorSelfFilter, processorSelfNames, processorResource},
		Exporters:  []string{exporterClickHouseMetrics},
	}
}
