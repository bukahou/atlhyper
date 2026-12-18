package capacity

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3"
	"AtlHyper/model_v3/metrics"
)

const (
	resourceCPU    = "cpu"
	resourceMemory = "memory"
)

// usageAgg 一个工作负载里一个容器在窗口内的实际用量（各 Pod 的 P95 取最大，偏保守）
type usageAgg struct {
	cpuP95, cpuMax float64
	memP95, memMax float64
	first, last    time.Time
	spans          []timeSpan // 各 Pod 自己从第一个到最后一个读数的时段
}

type timeSpan struct{ from, to time.Time }

// coverageHours 各 Pod 的时段并起来有多少小时：副本重叠只算一次，几段之间的空当不算。
// 跨副本取最早与最晚会把「五天前 10 分钟 + 最后 10 分钟」算成 120 小时
func (a *usageAgg) coverageHours() float64 {
	spans := slices.Clone(a.spans)
	slices.SortFunc(spans, func(x, y timeSpan) int { return x.from.Compare(y.from) })
	var total time.Duration
	var cur timeSpan
	for i, s := range spans {
		switch {
		case i == 0:
			cur = s
		case !s.from.After(cur.to):
			if s.to.After(cur.to) {
				cur.to = s.to
			}
		default:
			total += cur.to.Sub(cur.from)
			cur = s
		}
	}
	if len(spans) > 0 {
		total += cur.to.Sub(cur.from)
	}
	return total.Hours()
}

// rightsize 由快照（申请与上限）与各容器的实际用量算「申请的和实际用的」
func rightsize(idx *workloadIndex, usage []metrics.ContainerUsage, p model.CapacityParams, planable func(kind string) bool) model.CapacityRightsizing {
	agg := map[string]map[string]*usageAgg{} // 工作负载键 → 容器名 → 用量
	for _, u := range usage {
		k := idx.workloadOf(u.Namespace, u.Pod)
		if k == "" {
			continue
		}
		if agg[k] == nil {
			agg[k] = map[string]*usageAgg{}
		}
		a := agg[k][u.Container]
		if a == nil {
			a = &usageAgg{}
			agg[k][u.Container] = a
		}
		a.cpuP95, a.cpuMax = math.Max(a.cpuP95, u.CPUP95), math.Max(a.cpuMax, u.CPUMax)
		a.memP95, a.memMax = math.Max(a.memP95, float64(u.MemP95)), math.Max(a.memMax, float64(u.MemMax))
		first, errFirst := time.Parse(time.RFC3339, u.FirstAt)
		if errFirst == nil && (a.first.IsZero() || first.Before(a.first)) {
			a.first = first
		}
		last, errLast := time.Parse(time.RFC3339, u.LastAt)
		if errLast == nil && last.After(a.last) {
			a.last = last
		}
		if errFirst == nil && errLast == nil && !last.Before(first) {
			a.spans = append(a.spans, timeSpan{from: first, to: last})
		}
	}

	out := model.CapacityRightsizing{Items: []model.RightsizingItem{}, Params: p}
	keys := make([]string, 0, len(idx.specs))
	for k := range idx.specs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		spec := idx.specs[k]
		item := rightsizeWorkload(spec, agg[k], p)
		switch item.Verdict {
		case model.RightsizeFine:
			out.Rest.Fine++
			continue
		case model.RightsizeNoData, model.RightsizeNoRequest:
			out.Rest.NoData++
			continue
		}
		item.Planable = item.Suggestion != nil && planable(spec.ref.Kind)
		out.Items = append(out.Items, item)
	}
	sort.SliceStable(out.Items, func(i, j int) bool {
		ri, rj := verdictRank[out.Items[i].Verdict], verdictRank[out.Items[j].Verdict]
		if ri != rj {
			return ri > rj
		}
		return savingsOf(out.Items[i]) > savingsOf(out.Items[j])
	})
	return out
}

// verdictRank 越要紧越大；工作负载的判断取它的容器里最要紧的那一项
var verdictRank = map[string]int{
	model.RightsizeTight: 4, model.RightsizeUnder: 3, model.RightsizeOver: 2, model.RightsizeFine: 1,
	model.RightsizeNoRequest: 0, model.RightsizeNoData: 0,
}

func savingsOf(it model.RightsizingItem) float64 {
	if it.Suggestion == nil {
		return 0
	}
	return it.Suggestion.Savings
}

func rightsizeWorkload(spec *workloadSpec, usage map[string]*usageAgg, p model.CapacityParams) model.RightsizingItem {
	item := model.RightsizingItem{Workload: spec.ref, Pods: spec.pods, Containers: []model.RightsizingContainer{}, Verdict: model.RightsizeNoData}
	var best *model.RightsizingSuggestion
	bestRank := -1
	for _, c := range spec.containers {
		u := usage[c.Name]
		hours, coverage := 0.0, 0.0
		if u != nil && !u.first.IsZero() {
			hours = u.last.Sub(u.first).Hours()
			item.DataHours = math.Max(item.DataHours, round1(hours))
			coverage = u.coverageHours()
		}
		enough := u != nil && hours >= float64(p.MinUsageHours)
		cpuReq, cpuLim := quantity(c.Requests, resourceCPU), quantity(c.Limits, resourceCPU)
		memReq, memLim := quantity(c.Requests, resourceMemory), quantity(c.Limits, resourceMemory)
		rc := model.RightsizingContainer{Name: c.Name}
		if enough {
			rc.CPU = judge(cpuReq, cpuLim, u.cpuP95, u.cpuMax, p)
			rc.Memory = judge(memReq, memLim, u.memP95, u.memMax, p)
		} else {
			rc.CPU = model.ResourceUse{Request: cpuReq, Limit: cpuLim, Verdict: model.RightsizeNoData}
			rc.Memory = model.ResourceUse{Request: memReq, Limit: memLim, Verdict: model.RightsizeNoData}
		}
		item.Containers = append(item.Containers, rc)
		for _, r := range []struct {
			name string
			use  model.ResourceUse
			step float64
		}{{resourceMemory, rc.Memory, float64(p.MemStepBytes)}, {resourceCPU, rc.CPU, p.CPUStepCores}} {
			if verdictRank[r.use.Verdict] > verdictRank[item.Verdict] {
				item.Verdict = r.use.Verdict
			}
			if r.use.Verdict == model.RightsizeOver && coverage < float64(p.MinUsageHours) {
				// 调低申请只认真正覆盖够长的读数；调高照旧（少报一次调高的代价比少报一次调低大）
				if item.LowerHeld == nil {
					item.LowerHeld = &model.RightsizingHeld{Container: c.Name, Resource: r.name, CoverageHours: round1(coverage),
						NeedHours: float64(p.MinUsageHours), ShortHours: round1(float64(p.MinUsageHours) - coverage)}
				}
				continue
			}
			s := suggest(c.Name, r.name, r.use, r.step, spec.pods, p)
			if s == nil {
				continue
			}
			// 同一档里内存优先（排在前面）；申请调低的按省得多的
			rank := verdictRank[r.use.Verdict]*1e15 + int(math.Min(s.Savings/math.Max(r.step, 1e-9), 1e14))
			if rank > bestRank {
				best, bestRank = s, rank
			}
		}
	}
	item.Suggestion = best
	if item.Verdict == model.RightsizeOver && best == nil && item.LowerHeld == nil {
		item.Verdict = model.RightsizeFine // 取整后建议值不比现在低：不算多
	}
	return item
}

// judge 一项资源的判断：顶着上限 > 比申请多 > 不到申请的 OverRatio > 合适
func judge(req, lim *float64, p95, max float64, p model.CapacityParams) model.ResourceUse {
	u := model.ResourceUse{Request: req, Limit: lim, P95: ptr(round3(p95)), Max: ptr(round3(max)), Verdict: model.RightsizeFine}
	switch {
	case lim != nil && p95 >= *lim*p.TightRatio:
		u.Verdict = model.RightsizeTight
	case req == nil:
		u.Verdict = model.RightsizeNoRequest
	case p95 > *req:
		u.Verdict = model.RightsizeUnder
	case p95 < *req*p.OverRatio:
		u.Verdict = model.RightsizeOver
	}
	return u
}

// suggest 一项资源该改成多少；不用改时为 nil。只降申请、不降上限（降上限会让容器被终止）
func suggest(container, resource string, u model.ResourceUse, step float64, pods int, p model.CapacityParams) *model.RightsizingSuggestion {
	if u.P95 == nil {
		return nil
	}
	switch u.Verdict {
	case model.RightsizeTight:
		to := roundUp(*u.Max*p.LimitFactor, step)
		if u.Limit != nil && to <= *u.Limit {
			to = roundUp(*u.Limit+step, step)
		}
		return &model.RightsizingSuggestion{Code: model.SuggestRaiseLimit, Container: container, Resource: resource, From: u.Limit, To: to}
	case model.RightsizeUnder:
		to := roundUp(*u.P95*p.SuggestFactor, step)
		if u.Limit != nil && to > *u.Limit {
			to = *u.Limit // 申请不超过上限；顶到上限时由 tight 那一档处理
		}
		if u.Request != nil && to <= *u.Request {
			return nil
		}
		return &model.RightsizingSuggestion{Code: model.SuggestRaiseRequest, Container: container, Resource: resource, From: u.Request, To: to}
	case model.RightsizeOver:
		to := roundUp(*u.P95*p.SuggestFactor, step)
		if u.Request == nil || to >= *u.Request {
			return nil
		}
		return &model.RightsizingSuggestion{Code: model.SuggestLowerRequest, Container: container, Resource: resource, From: u.Request, To: to,
			Savings: round3((*u.Request - to) * float64(max(pods, 1)))}
	}
	return nil
}

// quantity 申请 / 上限里的一项：CPU 换成核，内存换成字节；没写为 nil
func quantity(m map[string]string, resource string) *float64 {
	s, ok := m[resource]
	if !ok || s == "" {
		return nil
	}
	if resource == resourceCPU {
		return ptr(float64(model_v3.ParseCPU(s)) / 1000)
	}
	return ptr(float64(model_v3.ParseMemory(s)))
}

// kubeQuantity 建议值写回 K8s 的数量写法：CPU 用毫核，内存用 Mi（建议值都按 64 MiB 取整过）
func kubeQuantity(resource string, v float64) string {
	if resource == resourceCPU {
		return fmt.Sprintf("%dm", int64(math.Round(v*1000)))
	}
	return fmt.Sprintf("%dMi", int64(math.Ceil(v/(1<<20))))
}

// roundUp 向上取整到 step 的倍数，至少一个 step
func roundUp(v, step float64) float64 {
	if step <= 0 {
		return v
	}
	n := math.Ceil(v/step - 1e-9)
	if n < 1 {
		n = 1
	}
	return round3(n * step)
}

func round3(v float64) float64 { return math.Round(v*1000) / 1000 }

func ptr(v float64) *float64 { return &v }
