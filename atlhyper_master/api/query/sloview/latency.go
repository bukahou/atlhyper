package sloview

import (
	"math"
	"sort"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	slomodel "AtlHyper/model_v3/slo"
)

// DomainDistribution 一个入口在 source 那份入口统计里合起来的分布：先反查它背后是哪些服务（windowed 是同一窗口的统计，
// 没有时用 recent，即最近 5 分钟的），再合并。AI 的入口 SLO 工具用
func DomainDistribution(domain string, source, windowed, recent []slomodel.IngressSLO, mappings []*model.SLORouteMapping) model.LatencyDistributionResponse {
	return LatencyDistribution(domain, source, ServiceKeysForDomain(domain, IngressForLookup(windowed, recent), mappings), nil)
}

// LatencyDistribution 合并这个域名背后各服务的入口统计（延迟分布、状态码、按后端拆开的 5xx）；没有请求时各分布是空数组（不是 null）。
// SLO 页与 AI 的入口 SLO 工具用同一个。
// page 给后端服务的服务页名字（namespace/name，见 service.QueryServices.ServicePageRef）；nil 时就是服务自己的名字
func LatencyDistribution(domain string, ingressList []slomodel.IngressSLO, serviceKeys map[string]bool, page func(ref string) string) model.LatencyDistributionResponse {
	// 合并所有 service 的 IngressSLO 数据
	var totalRequests int64
	var matched []slomodel.IngressSLO // 这个域名下的服务
	statusCodes := []model.StatusCodeBreakdown{}
	buckets := []model.LatencyBucket{}

	backends := []model.SLOBackendErrors{}
	var total5xx int64

	// 聚合 map
	statusMap := make(map[string]int64)
	bucketMap := make(map[float64]int64) // le → count（有上界的桶）
	var overflow int64                   // 超出最后一个边界的
	var lastBound float64

	for _, ing := range ingressList {
		if !serviceKeys[ing.ServiceKey] {
			continue
		}

		totalRequests += ing.TotalRequests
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

	estimated, _ := slomodel.P95Floor(matched)
	return model.LatencyDistributionResponse{
		Domain:        domain,
		Estimated:     estimated,
		TotalRequests: totalRequests,
		Buckets:       buckets,
		StatusCodes:   statusCodes,
		Backends:      backends,
	}
}
