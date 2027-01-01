package sloview

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
	slomodel "AtlHyper/model_v3/slo"
)

// EntryJudge 入口（域名）现在的状态：快照里最近 5 分钟的入口数据（SLOIngress），按这个域名的 SLO 目标判。
// 目标的取法与 SLO 页相同（没配过的域名用默认目标）；nil 表示目标没读到，一律未知
type EntryJudge struct {
	recent  map[string]slomodel.IngressSLO
	targets map[string]model.SLOTargetResponse
}

// NewEntryJudge recent 是快照里的 SLOIngress（固定是最近 5 分钟），targets 是集群的 SLO 目标
func NewEntryJudge(recent []slomodel.IngressSLO, targets []model.SLOTargetResponse) *EntryJudge {
	j := &EntryJudge{recent: make(map[string]slomodel.IngressSLO, len(recent)), targets: buildTargetMap(targets)}
	for _, ing := range recent {
		j.recent[ing.ServiceKey] = ing
	}
	return j
}

// Status 这个域名现在的状态（healthy / warning / critical / unknown，与 SLO 页同一组取值）：
// backends 是路由里这个域名的后端（namespace/name），它们最近 5 分钟的请求合起来，错误率超目标为 critical、P95 超目标为 warning；
// 这 5 分钟没有请求时为 unknown
func (j *EntryJudge) Status(host string, backends []string) string {
	if j == nil {
		return statusUnknown
	}
	seen := map[string]bool{}
	var items []slomodel.IngressSLO
	for _, b := range backends {
		if seen[b] {
			continue
		}
		seen[b] = true
		if ing, ok := j.recent[b]; ok {
			items = append(items, ing)
		}
	}
	now := mergeIngress(items)
	if now == nil {
		return statusUnknown
	}
	t := resolveTarget(j.targets, host)
	return slo.DetermineStatus(now.TotalRequests, now.BadRequests, t.Availability, now.JudgedP95(), t.P95Latency)
}

// mergeIngress 一个域名下几个后端的数合起来：请求与错误相加；分位数按各后端的延迟桶相加后取，
// 有请求却没有桶时退回按请求量加权（只是近似）。没有请求时为 nil（可用性不是 0）
func mergeIngress(items []slomodel.IngressSLO) *model.SLOMetrics {
	var total, bad int64
	var rps, weightedP95, weightedP99 float64
	for _, ing := range items {
		total += ing.TotalRequests
		bad += ing.TotalErrors
		rps += ing.RPS
		weightedP95 += ing.P95Ms * float64(ing.TotalRequests)
		weightedP99 += ing.P99Ms * float64(ing.TotalRequests)
	}
	if total == 0 {
		return nil
	}
	p95, p99 := int(weightedP95/float64(total)), int(weightedP99/float64(total))
	if q, ok := slomodel.MergedPercentiles(items, 0.95, 0.99); ok {
		p95, p99 = int(q[0]), int(q[1])
	}
	estimated, floor := slomodel.P95Floor(items)
	return &model.SLOMetrics{
		P95Estimated:   estimated,
		P95Floor:       int(floor),
		Availability:   slo.CalculateAvailability(total, bad),
		P95Latency:     p95,
		P99Latency:     p99,
		ErrorRate:      slo.CalculateErrorRate(total, bad),
		RequestsPerSec: rps,
		TotalRequests:  total,
		GoodRequests:   total - bad,
		BadRequests:    bad,
	}
}
