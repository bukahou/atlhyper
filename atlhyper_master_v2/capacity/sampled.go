package capacity

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// 调低申请要证明首末之间一直有读数（漏掉的那几段里可能有峰值）：按整点小时数，CPU 与内存各算各的。
// 证明 = 这批读数都带了按小时的样本情况（新版 Agent）+ 有读数的小时并起来够 MinUsageHours
// + 工作负载并起来、现在的每个 Pod 各自，从第一个有读数的小时到最近一个整点小时里有读数的小时都够 lowerMinSampledPct。
// 并起来管滚动更新（换了 Pod 名，前后接上就算连续）；现在的 Pod 各自要够，管「一个副本有读数、另一个没有」——
// 已经不在的历史 Pod 只算进并起来的那份，⛔ 不当成现在的副本。调高申请不看这些（少报一次调高的代价比少报一次调低大）

// lowerMinSampledPct 中间至少这么多比例（%）的整点小时有读数，才给调低申请
const lowerMinSampledPct = 95

type hourSet map[int64]bool

// addSpans 一段段的 [From, To) 记成小时号；解析不了的段跳过（少记 = 更难证明，偏保守）
func (h hourSet) addSpans(spans []metrics.HourSpan) {
	for _, s := range spans {
		from, errFrom := time.Parse(time.RFC3339, s.From)
		to, errTo := time.Parse(time.RFC3339, s.To)
		if errFrom != nil || errTo != nil {
			continue
		}
		for hour := from.Unix() / 3600; hour < to.Unix()/3600; hour++ {
			h[hour] = true
		}
	}
}

func (h hourSet) bounds() (first, last int64, ok bool) {
	for hour := range h {
		if !ok || hour < first {
			first = hour
		}
		if !ok || hour > last {
			last = hour
		}
		ok = true
	}
	return first, last, ok
}

// shareSince 从 first 到 last（含）有读数的小时数与总小时数；last < first 时都是 0
func (h hourSet) shareSince(first, last int64) (sampled, span int64) {
	if last < first {
		return 0, 0
	}
	for hour := range h {
		if hour >= first && hour <= last {
			sampled++
		}
	}
	return sampled, last - first + 1
}

// continuous 从第一个有读数的小时到 last（含）有读数的小时够不够 lowerMinSampledPct；还没到 last 就开始的（这一个小时里刚起来的）算够
func (h hourSet) continuous(last int64) (ok bool, sampled, span int64) {
	first, _, any := h.bounds()
	if !any {
		return false, 0, 0
	}
	sampled, span = h.shareSince(first, last)
	return span == 0 || sampled*100 >= span*lowerMinSampledPct, sampled, span
}

// resourceSampled 一项资源有读数的小时：工作负载并起来的，与各 Pod 各自的
type resourceSampled struct {
	union hourSet
	byPod map[string]hourSet
}

func (r *resourceSampled) add(pod string, spans []metrics.HourSpan) {
	if r.union == nil {
		r.union, r.byPod = hourSet{}, map[string]hourSet{}
	}
	if r.byPod[pod] == nil {
		r.byPod[pod] = hourSet{}
	}
	r.union.addSpans(spans)
	r.byPod[pod].addSpans(spans)
}

// sampleEnds 这批读数里各项资源最近一个有读数的小时（整个集群的「现在」）；没有时为 -1
type sampleEnds map[string]int64

func (e sampleEnds) note(resource string, h hourSet) {
	if _, last, ok := h.bounds(); ok && last > e.at(resource) {
		e[resource] = last
	}
}

func (e sampleEnds) at(resource string) int64 {
	if v, ok := e[resource]; ok {
		return v
	}
	return -1
}

// lowerProof 一项资源能不能调低申请；不能时给原因与数（Estimate 由调用方填）
func lowerProof(u *usageAgg, resource string, pods []string, end int64, p model.CapacityParams) *model.RightsizingHeld {
	held := &model.RightsizingHeld{Resource: resource}
	if !u.hourly {
		held.Reason = model.RightsizingHeldNoHourly
		return held
	}
	rs := u.sampled[resource]
	if n := float64(len(rs.union)); n < float64(p.MinUsageHours) {
		held.Reason, held.CoverageHours, held.NeedHours, held.ShortHours = model.RightsizingHeldShort, n, float64(p.MinUsageHours), float64(p.MinUsageHours)-n
		return held
	}
	// 最近一个整点小时可能还没轮到采（采样在小时边上），比到它的前一个小时
	last := end - 1
	if ok, sampled, span := rs.union.continuous(last); !ok {
		held.Reason, held.CoverageHours, held.SpanHours, held.NeedPct = model.RightsizingHeldGaps, float64(sampled), float64(span), lowerMinSampledPct
		return held
	}
	uncovered := 0
	for _, pod := range pods {
		h := rs.byPod[pod]
		_, podLast, any := h.bounds()
		if ok, _, _ := h.continuous(last); !any || podLast < last || !ok {
			uncovered++
		}
	}
	if uncovered > 0 {
		held.Reason, held.UncoveredPods, held.Pods, held.NeedPct = model.RightsizingHeldReplica, uncovered, len(pods), lowerMinSampledPct
		return held
	}
	return nil
}
