package collectorconfig

import (
	"strings"
	"time"
)

type memoryLimiter struct {
	CheckInterval string `json:"check_interval"`
	LimitMiB      int    `json:"limit_mib"`
	SpikeLimitMiB int    `json:"spike_limit_mib"`
}

func limitMemory(p MemoryParams) memoryLimiter {
	return memoryLimiter{CheckInterval: "1s", LimitMiB: p.LimitMiB, SpikeLimitMiB: p.SpikeLimitMiB}
}

type k8sAttributes struct {
	AuthType       string           `json:"auth_type"`
	Extract        k8sExtract       `json:"extract"`
	PodAssociation []podAssociation `json:"pod_association"`
}

type k8sExtract struct {
	Metadata []string   `json:"metadata"`
	Labels   []podLabel `json:"labels"`
}

type podAssociation struct {
	Sources []associationSource `json:"sources"`
}

type associationSource struct {
	From string `json:"from"`
	Name string `json:"name,omitempty"`
}

const attributeImageTag = "container.image.tag"

// attachPodInfo 按来源的 Pod 给数据带上 K8s 的名字。
//
//   - 对 Pod 的办法依次是：数据自己带的 Pod UID、命名空间加 Pod 名、只有 Pod 名、Pod IP、连过来的地址。哪一种的几项都有值就按它对，
//     对不上也不再试下一种。只有名字的排在后面：两个命名空间里可以有同名的 Pod（StatefulSet 常见）。
//     最后一种要在排队攒批（见 storeInClickHouse）之前，之后就没有连接了；认出来的可能是客户自己的采集器，见 forwarded.go。
//   - ⛔ 不加 filter.node_from_env_var：那是每台节点一个采集器时的写法，只有一个时加了就只认得自己那台节点上的 Pod。
//   - 三种工作负载的名字都要：Agent 认服务落在哪，是按工作负载对 K8s 对象的。
func attachPodInfo() k8sAttributes {
	return k8sAttributes{
		AuthType: authServiceAccount,
		Extract: k8sExtract{Metadata: []string{
			"k8s.pod.name", "k8s.pod.uid", "k8s.deployment.name", "k8s.statefulset.name", "k8s.daemonset.name",
			"k8s.namespace.name", "k8s.node.name", "k8s.pod.start_time",
			attributeImageTag, // 由 stampResource 当成版本
			attributeImageName,
		}, Labels: readForwarderLabels()},
		PodAssociation: []podAssociation{
			byAttributes("k8s.pod.uid"),
			byAttributes("k8s.namespace.name", "k8s.pod.name"),
			byAttributes("k8s.pod.name"),
			byAttributes("k8s.pod.ip"),
			{Sources: []associationSource{{From: "connection"}}},
		},
	}
}

// byAttributes 按数据自己带的这几个属性对，几个都对得上才算
func byAttributes(names ...string) podAssociation {
	var a podAssociation
	for _, name := range names {
		a.Sources = append(a.Sources, associationSource{From: "resource_attribute", Name: name})
	}
	return a
}

type resourceProcessor struct {
	Attributes []attributeAction `json:"attributes"`
}

type attributeAction struct {
	Key           string `json:"key"`
	Value         string `json:"value,omitempty"`
	FromAttribute string `json:"from_attribute,omitempty"`
	Action        string `json:"action"`
}

// stampResource 每条都写上集群名；应用没有自己报版本的，用镜像的标签当版本（insert 不盖掉应用报的）。
// 集群名写两个键：cluster.name 是一直在写的自定义键，k8s.cluster.name 是 OpenTelemetry 的标准键
func stampResource(clusterName string) resourceProcessor {
	return resourceProcessor{Attributes: []attributeAction{
		{Key: "cluster.name", Value: literal(clusterName), Action: "upsert"},
		{Key: "k8s.cluster.name", Value: literal(clusterName), Action: "upsert"},
		{Key: "service.version", FromAttribute: attributeImageTag, Action: "insert"},
	}}
}

// literal 参数里的 $ 原样写进去：采集器会把配置里的 $ 当成变量展开，$$ 才是一个 $
func literal(value string) string { return strings.ReplaceAll(value, "$", "$$") }

// ignoreErrors 一条语句在某条数据上算不出来时跳过它，不丢数据
const ignoreErrors = "ignore"

// silentErrors 同 ignoreErrors，并且不记日志：给算不出来是常有的事的语句，不然一条数据一行，采集器自己的日志就刷满了
const silentErrors = "silent"

type metricFilter struct {
	ErrorMode string `json:"error_mode"`
	// Conditions 对得上任何一条的就丢掉
	Conditions []string `json:"metric_conditions"`
}

// unwritableFilter 几种信号各自对得上任何一条的就丢掉
type unwritableFilter struct {
	ErrorMode string   `json:"error_mode"`
	Traces    []string `json:"trace_conditions"`
	Metrics   []string `json:"metric_conditions"`
	Logs      []string `json:"log_conditions"`
}

// oldestStorable 保留期再长，早于这么久的也不收
const oldestStorable = 90 * 24 * time.Hour

// dropUnwritable 会让整批写不进去的先滤掉，别的照写：
//   - 没有类型的指标：里面没有数，写库的那一步遇到一个就把整批退回来。
//   - 早于保留期的：表按天分区，一次写入跨 100 天以上 ClickHouse 整批拒绝（应用补发很久以前的数据时会这样）；收下了也马上会被删掉。
//     没写时刻的日志留着，库里用的是收到它的时刻。
func dropUnwritable(retention time.Duration) unwritableFilter {
	expired := ` < Now() - Duration("` + shortDuration(min(retention, oldestStorable)) + `")`
	return unwritableFilter{
		ErrorMode: ignoreErrors,
		Traces:    []string{`span.start_time` + expired},
		Metrics:   []string{`metric.type == METRIC_DATA_TYPE_NONE`, `datapoint.time` + expired},
		Logs:      []string{`log.time_unix_nano != 0 and log.time` + expired},
	}
}

// keepKubeletUsage kubelet 给的指标只留 Agent 查的这几个
func keepKubeletUsage() metricFilter {
	return metricFilter{ErrorMode: ignoreErrors, Conditions: []string{
		`metric.name != "k8s.pod.cpu.usage" and metric.name != "k8s.pod.memory.working_set" and metric.name != "container.cpu.usage" and metric.name != "container.memory.working_set"`,
	}}
}

// keepScraped 从抓来的里只留这几个指标：抓取自己附带的几个（up、scrape_*）不要；上一次有、这一次没有的序列会补一个标着
// 「没有读数」的点，数值是 0，也不要：入库后会被当成真的是 0
func keepScraped(names []string) metricFilter {
	var others []string
	for _, name := range names {
		others = append(others, `metric.name != "`+name+`"`)
	}
	return metricFilter{ErrorMode: ignoreErrors, Conditions: []string{
		strings.Join(others, " and "),
		`datapoint.flags == FLAG_NO_RECORDED_VALUE`,
	}}
}

// dropScrapeIdentity 抓取给资源写的任务名、地址不要，用不到
const dropScrapeIdentity = `keep_keys(attributes, ["k8s.node.name"])`

type spanFilter struct {
	ErrorMode string         `json:"error_mode"`
	Traces    spanConditions `json:"traces"`
}

type spanConditions struct {
	Span []string `json:"span"`
}

// healthPaths 通行的健康检查路径，整段对得上才算：Spring Boot 的 /actuator/health；K8s 一路的 /healthz、/livez、/readyz（后面可以再分项）；
// /health 与它的 live、ready、started（MicroProfile、Quarkus、.NET）；Prometheus 一路的 /-/healthy、/-/ready。
// /health 后面跟别的不算，/ready、/live、/status 也不算：可能是业务接口
const healthPaths = `^(/actuator/health(/.*)?|/(healthz|livez|readyz)(/.*)?|(/q)?/health(/(live|ready|started))?|/-/(healthy|ready))$`

// dropHealthSpans 探针打的健康检查不进链路：量大、每条都一样，还会把服务的平均耗时拉低
func dropHealthSpans() spanFilter {
	return spanFilter{ErrorMode: ignoreErrors, Traces: spanConditions{Span: []string{
		`IsMatch(attributes["http.route"], "` + healthPaths + `")`,
		`IsMatch(attributes["url.path"], "` + healthPaths + `")`,
	}}}
}

type transform struct {
	ErrorMode string            `json:"error_mode,omitempty"`
	Traces    []statementsGroup `json:"trace_statements,omitempty"`
	Metrics   []statementsGroup `json:"metric_statements,omitempty"`
	Logs      []statementsGroup `json:"log_statements,omitempty"`
}

type statementsGroup struct {
	Context    string   `json:"context"`
	Statements []string `json:"statements"`
}

// restoreInstance 指标换成 OpenTelemetry 的写法之后，把 Agent 查询要的两处补回来：
// 每个数据点的 instance，与节点指标的 net.host.name（Agent 按它认是哪台节点）
func restoreInstance() transform {
	return transform{Metrics: []statementsGroup{
		{Context: "datapoint", Statements: []string{
			`set(attributes["instance"], resource.attributes["service.instance.id"]) where resource.attributes["service.instance.id"] != nil`,
		}},
		{Context: "resource", Statements: []string{
			`set(attributes["net.host.name"], attributes["server.address"]) where attributes["service.name"] == "` + nodeExporterJob + `"`,
		}},
	}}
}

// normalizeIngress 把入口的指标换成与实现无关的 ingress_* 一组，Agent 只认这一组：
//
//	ingress_request_total{namespace, service, port, status_class}
//	ingress_request_duration_bucket{namespace, service, port}，桶的边界是毫秒
//
// 现在对的是 Cilium Gateway 的 Envoy。它的 envoy_cluster_name 形如
// "<Gateway 所在的命名空间>/cilium-gateway-<网关>/<后端的命名空间>_<服务>_<端口>"，envoy_response_code_class 是 "2" 这样的一位数。
// 换一种入口时在这里加一组带 where 的语句，不改 Agent。
func normalizeIngress() transform {
	return transform{ErrorMode: ignoreErrors, Metrics: []statementsGroup{
		{Context: "datapoint", Statements: []string{
			// 去掉前缀，剩下 <命名空间>_<服务>_<端口>
			`set(attributes["_cn"], attributes["envoy_cluster_name"]) where attributes["envoy_cluster_name"] != nil`,
			`replace_pattern(attributes["_cn"], "^[^/]+/cilium-gateway-[^/]+/", "") where attributes["_cn"] != nil`,
			// 服务名自己可能带下划线，所以从两头认，中间剩下的是服务名
			`set(attributes["namespace"], ExtractPatterns(attributes["_cn"], "^(?P<ns>[a-z0-9-]+)_")["ns"]) where attributes["_cn"] != nil`,
			`set(attributes["port"], ExtractPatterns(attributes["_cn"], "_(?P<p>[0-9]+)$")["p"]) where attributes["_cn"] != nil`,
			`set(attributes["service"], ExtractPatterns(attributes["_cn"], "^[a-z0-9-]+_(?P<svc>.+)_[0-9]+$")["svc"]) where attributes["_cn"] != nil`,
			`set(attributes["status_class"], attributes["envoy_response_code_class"]) where attributes["envoy_response_code_class"] != nil`,
			// 中间用的与实现专有的标签不带出去
			`delete_key(attributes, "_cn")`,
			`delete_key(attributes, "envoy_cluster_name")`,
			`delete_key(attributes, "envoy_response_code_class")`,
		}},
		{Context: "metric", Statements: []string{
			`set(name, "ingress_request_total") where name == "envoy_cluster_upstream_rq_xx"`,
			`set(name, "ingress_request_timeout_total") where name == "envoy_cluster_upstream_rq_timeout"`,
			// 抓取时 _bucket、_count、_sum 已经合成一个没有后缀的分布，所以按没有后缀的名字对。
			// 桶的边界是毫秒：转换语句改不了边界那个数组，换算成秒由 Agent 的查询做
			`set(name, "ingress_request_duration_bucket") where name == "envoy_cluster_upstream_rq_time"`,
		}},
	}}
}
