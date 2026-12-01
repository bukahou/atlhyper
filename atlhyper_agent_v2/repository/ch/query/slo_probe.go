package query

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/slo"
)

// SubtractProbeResponses 入口统计里扣掉 AtlHyper 自己的外部探测。
//
// 探测从外面进来、经过同一个入口，会被入口算进请求数（5xx 还算进错误）：不扣的话，没人访问的入口
// 也有了「请求」，可用性被自己的探测撑着。只扣收到回应的那些（连不上的没到入口）。
//
// 域名对上入口条目：入口按域名统计时条目的 ServiceKey 就是域名；按后端统计时是路由里这个域名的后端。
// 一个域名对上不止一个条目（按路径分给几个后端）时，不知道探测落在哪一个，不扣 —— 宁可少扣，不扣错。
// 延迟分布不动：探测在所有请求里占比很小，桶里也分不出哪几个是探测。
func SubtractProbeResponses(items []slo.IngressSLO, counts map[string]repository.ProbeResponses, hostBackends map[string][]string, window time.Duration) {
	for host, c := range counts {
		if c.Total() == 0 {
			continue
		}
		match := -1
		for i := range items {
			key := items[i].ServiceKey
			if key == host || slices.Contains(hostBackends[host], key) {
				if match >= 0 {
					match = -2 // 不止一个
					break
				}
				match = i
			}
		}
		if match >= 0 {
			subtractOne(&items[match], c, window)
		}
	}
}

func subtractOne(it *slo.IngressSLO, c repository.ProbeResponses, window time.Duration) {
	byClass := map[string]int64{"2xx": c.Class2, "3xx": c.Class3, "4xx": c.Class4, "5xx": c.Class5}
	for i := range it.StatusCodes {
		if n, ok := byClass[it.StatusCodes[i].Code]; ok {
			it.StatusCodes[i].Count = max(0, it.StatusCodes[i].Count-n)
		}
	}
	it.TotalRequests = max(0, it.TotalRequests-c.Total())
	it.TotalErrors = max(0, min(it.TotalErrors-c.Class5, it.TotalRequests))
	it.SuccessRate, it.ErrorRate = 0, 0
	if it.TotalRequests > 0 {
		it.SuccessRate = roundTo(float64(it.TotalRequests-it.TotalErrors)/float64(it.TotalRequests)*100, 2)
		it.ErrorRate = roundTo(float64(it.TotalErrors)/float64(it.TotalRequests)*100, 2)
	}
	if sec := window.Seconds(); sec > 0 {
		it.RPS = roundRPS(float64(it.TotalRequests) / sec)
	}
}
