package podmetrics

import (
	"cmp"
	"math"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// throttlingView CPU 曲线带来的被限流的情况，按容器合起来，补上没有数的容器各是为什么没有。
// containers 是快照里这个 Pod 或工作负载的容器；对象已经不在快照里时是空的，只说得出采到了的
func throttlingView(data *metrics.PodSeries, containers []containerResources) *model.PodThrottling {
	switch {
	case data.ThrottlingFailed:
		return &model.PodThrottling{Status: model.ThrottlingFailed, Containers: []model.ContainerThrottling{}}
	case data.Throttling == nil:
		return nil
	}
	out := &model.PodThrottling{Status: model.ThrottlingNoData, Containers: measuredThrottling(data.Throttling)}
	if len(out.Containers) > 0 {
		out.Status, out.Level = model.ThrottlingMeasured, out.Containers[0].Level
	}
	missing, unlimited := 0, 0
	for _, c := range containers {
		if slices.ContainsFunc(out.Containers, func(have model.ContainerThrottling) bool { return have.Name == c.name }) {
			continue
		}
		status := model.ThrottlingNoData
		if c.limits["cpu"] == "" {
			status = model.ThrottlingNoLimit
			unlimited++
		} else {
			missing++
		}
		out.Containers = append(out.Containers, model.ContainerThrottling{Name: c.name, Status: status})
	}
	if out.Status == model.ThrottlingNoData && unlimited > 0 && missing == 0 {
		out.Status = model.ThrottlingNoLimit
	}
	return out
}

// measuredThrottling 有数的容器，被限得多的在前
func measuredThrottling(rows []metrics.ContainerThrottling) []model.ContainerThrottling {
	type sums struct {
		periods, throttled, seconds, worstPct float64
		worstPod                              string
	}
	byName, order := map[string]*sums{}, []string{}
	for _, r := range rows {
		s := byName[r.Container]
		if s == nil {
			s = &sums{worstPod: r.Pod}
			byName[r.Container], order = s, append(order, r.Container)
		}
		s.periods, s.throttled, s.seconds = s.periods+r.Periods, s.throttled+r.ThrottledPeriods, s.seconds+r.ThrottledSeconds
		if pct := sharePct(r.ThrottledPeriods, r.Periods); pct > s.worstPct {
			s.worstPod, s.worstPct = r.Pod, pct
		}
	}
	out := make([]model.ContainerThrottling, 0, len(order))
	for _, name := range order {
		s := byName[name]
		pct, seconds, level := sharePct(s.throttled, s.periods), math.Round(s.seconds*10)/10, model.ThrottlingLevelOf(s.worstPct)
		out = append(out, model.ContainerThrottling{Name: name, Status: model.ThrottlingMeasured, Level: &level,
			Pct: &pct, WorstPod: &s.worstPod, WorstPct: &s.worstPct, StoppedSeconds: &seconds})
	}
	slices.SortStableFunc(out, func(a, b model.ContainerThrottling) int {
		return cmp.Or(cmp.Compare(*b.WorstPct, *a.WorstPct), cmp.Compare(*b.Pct, *a.Pct))
	})
	return out
}

// sharePct part 占 whole 的百分之几，一位小数；一段都没有（容器一直闲着）时是 0
func sharePct(part, whole float64) float64 {
	if whole <= 0 {
		return 0
	}
	return math.Round(part/whole*1000) / 10
}
