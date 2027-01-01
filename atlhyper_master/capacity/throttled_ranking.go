package capacity

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// throttled_ranking.go 整个集群里谁的 CPU 被限流得最厉害。用的是算「申请的和实际用的」时取回来的同一份数，不另查

// throttledNow 被限过的各容器，占得最多的在前；一个工作负载的几个 Pod 合成一条，写最厉害的那个
func throttledNow(idx *workloadIndex, usage []metrics.ContainerUsage) model.ThrottledRanking {
	worst := map[[2]string]model.ThrottledContainer{}
	for _, u := range usage {
		t := u.Throttling
		if t == nil || t.Periods <= 0 || t.ThrottledPeriods <= 0 {
			continue
		}
		key := idx.workloadOf(u.Namespace, u.Pod)
		spec := idx.specs[key]
		if spec == nil {
			continue
		}
		one := model.ThrottledContainer{Workload: spec.ref, Container: u.Container, Limit: spec.cpuLimitOf(u.Container),
			Pct: round1(t.ThrottledPeriods / t.Periods * 100), Minutes: round1(t.ThrottledPeriods * cfsPeriodMinutes), Pod: u.Pod}
		at := [2]string{key, u.Container}
		if was, ok := worst[at]; !ok || moreThrottled(one, was) < 0 {
			worst[at] = one
		}
	}
	items := slices.SortedFunc(maps.Values(worst), moreThrottled)
	return model.ThrottledRanking{Items: items[:min(len(items), model.ThrottledRankingKept)], Total: len(items)}
}

func moreThrottled(a, b model.ThrottledContainer) int {
	return cmp.Or(cmp.Compare(b.Pct, a.Pct), cmp.Compare(b.Minutes, a.Minutes), cmp.Compare(a.Workload.Namespace, b.Workload.Namespace),
		cmp.Compare(a.Workload.Name, b.Workload.Name), cmp.Compare(a.Container, b.Container), cmp.Compare(a.Pod, b.Pod))
}

// cpuLimitOf 模板里这个容器（含 sidecar）的 CPU 上限；没设为空串
func (w *workloadSpec) cpuLimitOf(container string) string {
	for _, c := range slices.Concat(w.containers, w.sidecars) {
		if c.Name == container {
			return c.Limits[resourceCPU]
		}
	}
	return ""
}

// Throttled 整个集群里 CPU 被限流的容器，占得最多的在前（AI 的容量工具用）
func (s *Service) Throttled(ctx context.Context, clusterID string) (*model.ThrottledRanking, error) {
	out := &model.ThrottledRanking{Items: []model.ThrottledContainer{}}
	r, err := s.repo.Get(ctx, clusterID, kindRightsizing, rightsizingKey)
	if err != nil || r == nil {
		return out, err
	}
	var rec rightsizingRecord
	if err := json.Unmarshal([]byte(r.ResultJSON), &rec); err != nil {
		return nil, fmt.Errorf("解析被限流的容器: %w", err)
	}
	if rec.Throttled == nil { // 这一样还没算过（改版前存的）
		return out, nil
	}
	return rec.Throttled, nil
}
