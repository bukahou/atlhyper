// ingress.go 入口流量的统一指标名：几种入口的采集各自换成它们再入库，查询只认它们 —— 采集与查询两端的对齐点。
//
// 采集端：common/collectorconfig（ingress.go）；查询端：atlhyper_agent_v2/repository/ch/query（slo_ingress_query.go）。

package metricnames

import "AtlHyper/model_v3/cluster"

// 入口流量
const (
	MetricIngressRequests = "ingress_request_total"
	MetricIngressTimeouts = "ingress_request_timeout_total"
	MetricIngressDuration = "ingress_request_duration_bucket"
	// MetricIngressSeen 这个实例抓到过：没有请求时别的几个都没有，靠它知道新出现的计数是从零开始数的
	MetricIngressSeen = "ingress_seen_total"
)

// 抓各种入口的任务名（会成为 service.name）：环境体检按它说抓到了哪一种
const (
	IngressJobNginx   = cluster.IngressNginx
	IngressJobTraefik = cluster.IngressTraefik
	IngressJobCilium  = cluster.IngressCilium
)
