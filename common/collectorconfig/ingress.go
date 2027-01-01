package collectorconfig

import (
	"fmt"
	"strings"

	"AtlHyper/common/metricnames"
)

// 入口的统一约定。查询那一侧只认这一组名字，不认识具体是哪一种入口：
//
//	ingress_request_total{namespace, service, port, route, status_class}
//	ingress_request_duration_bucket{namespace, service, port, route}，桶的边界与合计都是毫秒
//	ingress_seen_total：这个实例抓到过（值没有意义）。刚装好、还没有请求时别的都没有，靠它知道是从零开始数的
//
// status_class 是状态码的第一位（"2"）；route 是哪条路由对象，同一个后端挂在几条路由上时各数各的；port 与 route 有的入口给不出。
// namespace 空着 = 这一种入口把后端写成一个拼起来的名字，光看名字拆不开：原样放在 service 里，由 Station 拿集群里真的 Service 与路由去对。
//
// ⛔ 改标签的名字、多带一个标签，会让每条计数器在库里换成新的一条，从头累计的数会被当成新来的请求。
//
// 加一种入口：在 ingressKinds 里加一项，不改查询。
const (
	ingressRequests = metricnames.MetricIngressRequests
	ingressTimeouts = metricnames.MetricIngressTimeouts
	ingressDuration = metricnames.MetricIngressDuration
	ingressSeen     = metricnames.MetricIngressSeen
)

// processCPU 用官方 Go 客户端的程序都有这一个，没有请求时也有
const processCPU = "process_cpu_seconds_total"

const millisecondsPerSecond = "1000.0"

const (
	receiverIngress  = "prometheus/ingress"
	processorIngress = "transform/ingress_normalize"
)

// addIngress 单独一条管道：换名字的语句只对抓来的这几种做，应用自己推来的同名指标不受影响
func addIngress(c *config, kinds []ingressKind) {
	var jobs []scrapeJob
	for _, k := range kinds {
		jobs = append(jobs, k.job)
	}
	c.Receivers[receiverIngress] = scrape(jobs...)
	c.Processors[processorIngress] = normalizeIngress(kinds)
	c.Service.Pipelines["metrics/ingress"] = pipeline{
		Receivers:  []string{receiverIngress},
		Processors: []string{processorMemory, processorUnwritable, processorIngress, processorResource},
		Exporters:  []string{exporterClickHouseMetrics},
	}
}

// ingressKind 一种入口：抓谁、留哪几个指标、怎么换成统一的约定
type ingressKind struct {
	job        scrapeJob
	datapoints []string // 逐个数据点的语句，在前
	metrics    []string // 逐个指标的语句
}

// ingressKinds 认得出的入口。集群里没有的那几种找不到 Pod，不抓也不报错
func ingressKinds(opts ScrapeParams) []ingressKind {
	if !opts.Ingress {
		return nil
	}
	kinds := []ingressKind{communityNginx(), traefik()}
	if opts.CiliumEnvoy {
		kinds = append(kinds, ciliumEnvoy())
	}
	return kinds
}

// normalizeIngress 把各种入口的指标换成统一的约定
func normalizeIngress(kinds []ingressKind) transform {
	points, metrics := statementsGroup{Context: "datapoint"}, statementsGroup{Context: "metric"}
	for _, k := range kinds {
		points.Statements = append(points.Statements, k.datapoints...)
		metrics.Statements = append(metrics.Statements, k.metrics...)
	}
	return transform{ErrorMode: ignoreErrors, Metrics: []statementsGroup{points, metrics}}
}

// metricsPortName 官方安装包里指标端口的名字：几号由容器的声明说，⛔ 不写死
const metricsPortName = "metrics"

// podsLabelled 全集群里带这个标签的 Pod；挑选由 K8s 那边做，没有的时候这里一个对象都不收
func podsLabelled(label string, values ...string) []k8sDiscovery {
	return []k8sDiscovery{{Role: "pod", Selectors: []k8sSelector{{Role: "pod", Label: fmt.Sprintf("%s in (%s)", label, strings.Join(values, ", "))}}}}
}

// scrapeIngress 抓这几个名字的 Pod 上叫 metrics 的端口；keep 是留下的指标
func scrapeIngress(job string, apps []string, keep ...string) scrapeJob {
	return scrapeJob{
		JobName:       job,
		Interval:      "15s",
		Discovery:     podsLabelled("app.kubernetes.io/name", apps...),
		Relabel:       []relabelRule{keepMatching(metricsPortName, labelPodPort), copyLabel(labelPodNode, "node")},
		MetricRelabel: []relabelRule{keepMatching(anyOf(append(keep, processCPU)), labelMetricName)},
	}
}

// histogramParts 一个分布在抓到的时候是三样
func histogramParts(name string) string { return name + "_(bucket|count|sum)" }

const (
	nginxRequests = "nginx_ingress_controller_requests"
	nginxDuration = "nginx_ingress_controller_request_duration_seconds"
)

// communityNginx 社区版 ingress-nginx（与 RKE2 自带的那一份）。
//
// 它按路径、方法、域名各数一条：合起来只留后端、路由与状态码，不然一个大一点的入口几千条。
// 路由要留着：删掉一个 Ingress 时它那几条一起没有，合进同一个后端里会像是计数器归了零。
func communityNginx() ingressKind {
	job := scrapeIngress(metricnames.IngressJobNginx, []string{"ingress-nginx", "rke2-ingress-nginx"}, nginxRequests, histogramParts(nginxDuration))
	// 没有对上任何后端的（默认的 404 页）没有服务名，或写成一条横线
	job.MetricRelabel = append(job.MetricRelabel, dropMatching("nginx_.*;-?", labelMetricName, "service"))
	return ingressKind{
		job: job,
		datapoints: []string{
			`set(attributes["status_class"], Substring(attributes["status"], 0, 1)) where metric.name == "` + nginxRequests + `" and attributes["status"] != nil`,
			`set(attributes["route"], attributes["ingress"]) where IsMatch(metric.name, "^nginx_ingress_controller_") and attributes["ingress"] != nil`,
		},
		metrics: []string{
			sumOver(nginxRequests, "namespace", "service", "route", "status_class"),
			sumOver(nginxDuration, "namespace", "service", "route"),
			secondsToMilliseconds(nginxDuration),
			renameMetric(nginxRequests, ingressRequests),
			renameMetric(nginxDuration, ingressDuration),
			renameMetric(processCPU, ingressSeen),
		},
	}
}

const (
	traefikRequests = "traefik_service_requests_total"
	traefikDuration = "traefik_service_request_duration_seconds"
)

// traefik 它的 service 是拼起来的名字（shop-checkout-8080@kubernetes），原样带进去。
//
// 后端一个都没有时它直接回 503，不记在任何服务名下：这里看不到，靠从外面探测。
func traefik() ingressKind {
	job := scrapeIngress(metricnames.IngressJobTraefik, []string{"traefik"}, traefikRequests, histogramParts(traefikDuration))
	// 长连接的「耗时」是连了多久，不是等了多久
	job.MetricRelabel = append(job.MetricRelabel, dropMatching(histogramParts(traefikDuration)+";(websocket|sse)", labelMetricName, "protocol"))
	return ingressKind{
		job: job,
		datapoints: []string{
			`set(attributes["status_class"], Substring(attributes["code"], 0, 1)) where metric.name == "` + traefikRequests + `" and attributes["code"] != nil`,
		},
		metrics: []string{
			sumOver(traefikRequests, "service", "status_class"),
			sumOver(traefikDuration, "service"),
			secondsToMilliseconds(traefikDuration),
			renameMetric(traefikRequests, ingressRequests),
			renameMetric(traefikDuration, ingressDuration),
			// processCPU 改名那一句 communityNginx 里有了，几种共用
		},
	}
}

// ciliumEnvoy Cilium Gateway 底下的 Envoy。每台节点都有一个，但只有拿着入口地址的那台有请求，其余的抓到的是零，合计时不影响。
//
// 单独跑成一组 Pod 的（k8s-app=cilium-envoy）与放在 cilium 代理里的都认；指标端口有的版本不声明，那时按它的默认 9964。
// 它的 envoy_cluster_name 形如 "<Gateway 所在的命名空间>/cilium-gateway-<网关>/<后端的命名空间>_<服务>_<端口>"，
// envoy_response_code_class 是 "2" 这样的一位数，桶的边界本来就是毫秒。
func ciliumEnvoy() ingressKind {
	const declaredAddress = "__tmp_declared_address"
	return ingressKind{
		job: scrapeJob{
			JobName:   metricnames.IngressJobCilium,
			Interval:  "15s",
			Discovery: podsLabelled("k8s-app", "cilium-envoy", "cilium"),
			Relabel: []relabelRule{
				keepMatching("cilium-envoy;.*|cilium;envoy-metrics", labelPodApp, labelPodPort),
				copyLabel(labelAddress, declaredAddress),
				{SourceLabels: []string{labelPodIP}, TargetLabel: labelAddress, Replacement: "$$1:9964"},
				{SourceLabels: []string{labelPodPort, declaredAddress}, Regex: "envoy-metrics;(.+)", TargetLabel: labelAddress, Replacement: "$$1"},
				copyLabel(labelPodNode, "node"),
			},
			MetricRelabel: []relabelRule{
				// 只留算 SLO 要的三类：按状态码分的请求数、耗时分布、超时
				keepMatching("envoy_cluster_upstream_rq_xx|envoy_cluster_upstream_rq_time_(bucket|count|sum)|envoy_cluster_upstream_rq_timeout", labelMetricName),
				// 只要 Gateway 的后端。不要 Envoy 自己的：管理面、取配置的连接、网络策略用的出口
				keepMatching("[^/]+/cilium-gateway-.*", "envoy_cluster_name"),
			},
		},
		datapoints: []string{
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
		},
		metrics: []string{
			// 两个网关指着同一个后端时，去掉前缀之后是一模一样的两条
			sumOver(envoyRequests, "namespace", "service", "port", "status_class", "node"),
			sumOver(envoyTimeouts, "namespace", "service", "port", "node"),
			sumOver(envoyDuration, "namespace", "service", "port", "node"),
			renameMetric(envoyRequests, ingressRequests),
			renameMetric(envoyTimeouts, ingressTimeouts),
			renameMetric(envoyDuration, ingressDuration),
		},
	}
}

// 抓取时 _bucket、_count、_sum 已经合成一个没有后缀的分布
const (
	envoyRequests = "envoy_cluster_upstream_rq_xx"
	envoyTimeouts = "envoy_cluster_upstream_rq_timeout"
	envoyDuration = "envoy_cluster_upstream_rq_time"
)

// sumOver 只留这几个标签，别的标签不同的几条加起来（分布连桶一起加）
func sumOver(metric string, labels ...string) string {
	return fmt.Sprintf(`aggregate_on_attributes("sum", ["%s"]) where name == "%s"`, strings.Join(labels, `", "`), metric)
}

// secondsToMilliseconds 数、合计与桶的边界一起乘
func secondsToMilliseconds(metric string) string {
	return fmt.Sprintf(`scale_metric(%s, "ms") where name == "%s"`, millisecondsPerSecond, metric)
}

func renameMetric(from, to string) string {
	return fmt.Sprintf(`set(name, "%s") where name == "%s"`, to, from)
}
