package capacity

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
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
	throttled      float64 // CPU 经常被限流：占百分之几，各 Pod 取最厉害的；0 = 不经常
	first, last    time.Time
	// hourly 每一行都带了按小时的样本情况（新版 Agent）；有一行没带就证明不了，调低申请只给估算
	hourly  bool
	sampled map[string]*resourceSampled // 资源（cpu / memory）→ 有读数的小时
}

// rightsize 由快照（申请与上限）与各容器的实际用量算「申请的和实际用的」
func rightsize(idx *workloadIndex, usage []metrics.ContainerUsage, p model.CapacityParams, planable func(kind string) bool) model.CapacityRightsizing {
	agg := map[string]map[string]*usageAgg{} // 工作负载键 → 容器名 → 用量
	ends := sampleEnds{}
	for _, u := range usage {
		if u.Sampled != nil {
			cpu, mem := hourSet{}, hourSet{}
			cpu.addSpans(u.Sampled.CPU)
			mem.addSpans(u.Sampled.Memory)
			ends.note(resourceCPU, cpu)
			ends.note(resourceMemory, mem)
		}
		k := idx.workloadOf(u.Namespace, u.Pod)
		if k == "" {
			continue
		}
		if agg[k] == nil {
			agg[k] = map[string]*usageAgg{}
		}
		a := agg[k][u.Container]
		if a == nil {
			a = &usageAgg{hourly: true, sampled: map[string]*resourceSampled{resourceCPU: {}, resourceMemory: {}}}
			agg[k][u.Container] = a
		}
		if u.Sampled == nil {
			a.hourly = false
		} else {
			a.sampled[resourceCPU].add(u.Pod, u.Sampled.CPU)
			a.sampled[resourceMemory].add(u.Pod, u.Sampled.Memory)
		}
		a.cpuP95, a.cpuMax = math.Max(a.cpuP95, u.CPUP95), math.Max(a.cpuMax, u.CPUMax)
		a.memP95, a.memMax = math.Max(a.memP95, float64(u.MemP95)), math.Max(a.memMax, float64(u.MemMax))
		a.throttled = math.Max(a.throttled, throttledPct(u.Throttling, p))
		first, errFirst := time.Parse(time.RFC3339, u.FirstAt)
		if errFirst == nil && (a.first.IsZero() || first.Before(a.first)) {
			a.first = first
		}
		last, errLast := time.Parse(time.RFC3339, u.LastAt)
		if errLast == nil && last.After(a.last) {
			a.last = last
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
		item := rightsizeWorkload(spec, agg[k], p, ends)
		switch item.Verdict {
		case model.RightsizeFine:
			out.Rest.Fine++
			continue
		case model.RightsizeNoData, model.RightsizeNoRequest:
			out.Rest.NoData++
			if item.Verdict == model.RightsizeNoData && tooShort(spec, agg[k], p) {
				out.Rest.TooShort++
			}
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

// tooShort 有哪个容器的实际用量已经在采、只是还不满 MinUsageHours 小时
func tooShort(spec *workloadSpec, usage map[string]*usageAgg, p model.CapacityParams) bool {
	return slices.ContainsFunc(spec.containers, func(c cluster.ContainerDetail) bool {
		u := usage[c.Name]
		return u != nil && u.last.Sub(u.first).Hours() < float64(p.MinUsageHours)
	})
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

func rightsizeWorkload(spec *workloadSpec, usage map[string]*usageAgg, p model.CapacityParams, ends sampleEnds) model.RightsizingItem {
	item := model.RightsizingItem{Workload: spec.ref, Pods: spec.pods, Containers: []model.RightsizingContainer{}, Verdict: model.RightsizeNoData}
	var best *model.RightsizingSuggestion
	bestRank := -1
	for _, c := range spec.containers {
		u := usage[c.Name]
		rc, hours := containerUse(c, u, p)
		item.DataHours = math.Max(item.DataHours, round1(hours))
		item.Containers = append(item.Containers, rc)
		for _, r := range []struct {
			name string
			use  model.ResourceUse
			step float64
		}{{resourceMemory, rc.Memory, float64(p.MemStepBytes)}, {resourceCPU, rc.CPU, p.CPUStepCores}} {
			if verdictRank[r.use.Verdict] > verdictRank[item.Verdict] {
				item.Verdict = r.use.Verdict
			}
			s := suggest(c.Name, r.name, r.use, r.step, spec.pods, p)
			if s == nil {
				continue
			}
			if r.use.Verdict == model.RightsizeOver {
				// 调低申请要证明首末之间一直有读数（见 lowerProof）；证明不了只给估算。调高照旧
				if held := lowerProof(u, r.name, spec.podNames, ends.at(r.name), p); held != nil {
					if item.LowerHeld == nil {
						held.Container, held.Estimate = c.Name, s
						item.LowerHeld = held
					}
					continue
				}
			}
			// 同一档里内存优先（排在前面）；申请调低的按省得多的
			rank := verdictRank[r.use.Verdict]*1e15 + int(math.Min(s.Savings/math.Max(r.step, 1e-9), 1e14))
			if rank > bestRank {
				best, bestRank = s, rank
			}
		}
	}
	for _, c := range spec.sidecars { // 只列用量：不参与上面的判断与建议
		rc, _ := containerUse(c, usage[c.Name], p)
		rc.Sidecar = true
		item.Containers = append(item.Containers, rc)
	}
	item.Suggestion = best
	if item.Verdict == model.RightsizeOver && best == nil && item.LowerHeld == nil {
		item.Verdict = model.RightsizeFine // 取整后建议值不比现在低：不算多
	}
	return item
}

// containerUse 一个容器两项资源的申请、上限与实际用量；hours 有多久的读数，不够久时判不了
func containerUse(c cluster.ContainerDetail, u *usageAgg, p model.CapacityParams) (rc model.RightsizingContainer, hours float64) {
	if u != nil && !u.first.IsZero() {
		hours = u.last.Sub(u.first).Hours()
	}
	var cpu, mem *usedAmount
	if u != nil && hours >= float64(p.MinUsageHours) {
		cpu, mem = &usedAmount{u.cpuP95, u.cpuMax}, &usedAmount{u.memP95, u.memMax}
	}
	rc = model.RightsizingContainer{Name: c.Name, CPU: resourceUse(c, resourceCPU, cpu, p), Memory: resourceUse(c, resourceMemory, mem, p)}
	if u != nil {
		rc.CPU = withThrottled(rc.CPU, u.throttled)
	}
	return rc, hours
}

// usedAmount 一项资源的用量：95 分位与最大值
type usedAmount struct{ p95, max float64 }

// resourceUse 一个容器一项资源的申请、上限与判断；用量不够久（used 为 nil），或申请、上限的写法认不出时判不了（no_data）
func resourceUse(c cluster.ContainerDetail, resource string, used *usedAmount, p model.CapacityParams) model.ResourceUse {
	req, reqKnown := quantity(c.Requests, resource)
	lim, limKnown := quantity(c.Limits, resource)
	if used == nil || !reqKnown || !limKnown {
		return model.ResourceUse{Request: req, Limit: lim, Verdict: model.RightsizeNoData}
	}
	return judge(req, lim, used.p95, used.max, p)
}

// judge 一项资源的判断（CPU 另看有没有经常被限流，见 withThrottled）：顶着上限 > 比申请多 > 不到申请的 OverRatio > 合适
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
		if u.ThrottledPct != nil {
			to = raisedForThrottling(u, to, step, p)
		}
		return &model.RightsizingSuggestion{Code: model.SuggestRaiseLimit, Container: container, Resource: resource, From: u.Limit, To: to, ThrottledPct: u.ThrottledPct}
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

// quantity 申请 / 上限里的一项：CPU 换成核，内存换成字节。没写为 nil、true；写法认不出为 nil、false
func quantity(m map[string]string, resource string) (value *float64, known bool) {
	s := m[resource]
	if s == "" {
		return nil, true
	}
	parse, unit := kube.ParseMemory, 1.0
	if resource == resourceCPU {
		parse, unit = kube.ParseCPU, 1000
	}
	v, ok := parse(s)
	if !ok {
		return nil, false
	}
	return ptr(float64(v) / unit), true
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
