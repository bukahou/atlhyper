package sloview

import (
	"math"
	"sort"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	slomodel "AtlHyper/model_v3/slo"
)

// LatencyDistribution 合并这个域名背后各服务的入口统计（延迟分布、方法、状态码、按后端拆开的 5xx）；没有请求时各分布是空数组（不是 null）。
// SLO 页与 AI 的入口 SLO 工具用同一个。
// page 给后端服务的服务页名字（namespace/name，见 service.QueryServices.ServicePageRef）；nil 时就是服务自己的名字
func LatencyDistribution(domain string, ingressList []slomodel.IngressSLO, serviceKeys map[string]bool, page func(ref string) string) model.LatencyDistributionResponse {
	// 合并所有 service 的 IngressSLO 数据
	var totalRequests int64
	var totalRPS float64
	var weightedP50, weightedP95, weightedP99, weightedAvg float64
	var matched []slomodel.IngressSLO // 这个域名下的服务：分位数按它们的延迟桶相加后取
	methods := []model.MethodBreakdown{}
	statusCodes := []model.StatusCodeBreakdown{}
	buckets := []model.LatencyBucket{}

	backends := []model.SLOBackendErrors{}
	var total5xx int64

	// 聚合 map
	statusMap := make(map[string]int64)
	methodMap := make(map[string]int64)
	bucketMap := make(map[float64]int64) // le → count（有上界的桶）
	var overflow int64                   // 超出最后一个边界的
	var lastBound float64

	for _, ing := range ingressList {
		if !serviceKeys[ing.ServiceKey] {
			continue
		}

		totalRequests += ing.TotalRequests
		totalRPS += ing.RPS
		weightedP50 += ing.P50Ms * float64(ing.TotalRequests)
		weightedP95 += ing.P95Ms * float64(ing.TotalRequests)
		weightedP99 += ing.P99Ms * float64(ing.TotalRequests)
		weightedAvg += ing.AvgMs * float64(ing.TotalRequests)
		matched = append(matched, ing)

		// 聚合状态码；同时按后端记 5xx
		var errors5xx int64
		for _, sc := range ing.StatusCodes {
			statusMap[sc.Code] += sc.Count
			if sc.Code == "5xx" {
				errors5xx += sc.Count
			}
		}
		if ing.TotalRequests > 0 {
			ns, svc := slomodel.SplitServiceKey(ing.ServiceKey)
			pageService := svc
			if page != nil {
				if pns, pname, ok := strings.Cut(page(ns+"/"+svc), "/"); ok && pns == ns {
					pageService = pname
				}
			}
			backends = append(backends, model.SLOBackendErrors{Namespace: ns, Service: svc, PageService: pageService, Requests: ing.TotalRequests, Errors5xx: errors5xx})
			total5xx += errors5xx
		}

		// 聚合延迟桶
		for _, b := range ing.LatencyBuckets {
			// 旧版 Agent 把超出的那一桶写成 LE 0
			if b.Inf || b.LE == 0 {
				overflow += b.Count
				continue
			}
			bucketMap[b.LE] += b.Count
			lastBound = max(lastBound, b.LE)
		}

		// 聚合方法分布
		for _, m := range ing.Methods {
			methodMap[m.Method] += m.Count
		}
	}

	// 计算加权平均
	var p50, p95, p99, avg int
	if totalRequests > 0 {
		p50 = int(weightedP50 / float64(totalRequests))
		p95 = int(weightedP95 / float64(totalRequests))
		p99 = int(weightedP99 / float64(totalRequests))
		// 各服务的延迟桶相加后取分位；有请求却没有桶时留上面按请求量加权的近似
		if q, ok := slomodel.MergedPercentiles(matched, 0.50, 0.95, 0.99); ok {
			p50, p95, p99 = int(q[0]), int(q[1]), int(q[2])
		}
		avg = int(weightedAvg / float64(totalRequests))
	}

	// 构建状态码分布（按 code 升序）
	for code, count := range statusMap {
		if count > 0 {
			statusCodes = append(statusCodes, model.StatusCodeBreakdown{Code: code, Count: count})
		}
	}
	sort.Slice(statusCodes, func(i, j int) bool { return statusCodes[i].Code < statusCodes[j].Code })

	// 构建延迟分布桶（按 LE 升序）
	for le, count := range bucketMap {
		buckets = append(buckets, model.LatencyBucket{LE: le, Count: count})
	}
	sort.Slice(buckets, func(i, j int) bool { return buckets[i].LE < buckets[j].LE })
	if overflow > 0 {
		buckets = append(buckets, model.LatencyBucket{LE: lastBound, Count: overflow, Inf: true})
	}

	for i := range backends {
		if total5xx > 0 {
			backends[i].SharePct = math.Round(float64(backends[i].Errors5xx)/float64(total5xx)*1000) / 10
		}
	}
	sort.Slice(backends, func(i, j int) bool {
		a, b := backends[i], backends[j]
		if a.Errors5xx != b.Errors5xx {
			return a.Errors5xx > b.Errors5xx
		}
		if a.Requests != b.Requests {
			return a.Requests > b.Requests
		}
		return a.Namespace+"/"+a.Service < b.Namespace+"/"+b.Service
	})

	// 构建方法分布（按方法名排序）
	for method, count := range methodMap {
		methods = append(methods, model.MethodBreakdown{Method: method, Count: count})
	}
	sort.Slice(methods, func(i, j int) bool { return methods[i].Method < methods[j].Method })

	estimated, _ := slomodel.P95Floor(matched)
	return model.LatencyDistributionResponse{
		Domain:        domain,
		Estimated:     estimated,
		TotalRequests: totalRequests,
		P50LatencyMs:  p50,
		P95LatencyMs:  p95,
		P99LatencyMs:  p99,
		AvgLatencyMs:  &avg,
		Buckets:       buckets,
		Methods:       methods,
		StatusCodes:   statusCodes,
		Backends:      backends,
	}
}
