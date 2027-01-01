package chain

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

// PodSeriesReader Pod 的资源曲线（podmetrics 满足）；nil = Pod 一环没有曲线
type PodSeriesReader interface {
	PodSeries(ctx context.Context, clusterID, namespace, pod, metric string, w podmetrics.Window) (*model.PodSeriesView, error)
}

// podLane 一个 Pod 成员取到的结果
type podLane struct {
	view *model.PodSeriesView
	err  error
}

// fetchPodLanes 链里每个 Pod 成员的内存曲线（并发取；时间轴就是链的时间轴，每分钟一格）。
// 时间轴超过一次能取的格数时不取，返回 nil（这些环标 too_long）
func fetchPodLanes(ctx context.Context, pods PodSeriesReader, clusterID string, members []aiops.IncidentMember, from, to time.Time, step time.Duration) map[string]podLane {
	if pods == nil || int(to.Sub(from)/step)+1 > command.MaxPodSeriesPoints {
		return nil
	}
	w := podmetrics.Window{From: from, To: to.Add(step), Step: step} // 终点不含，往后一格才含最后一点
	out := map[string]podLane{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, m := range members {
		if m.EntityType != "pod" {
			continue
		}
		wg.Add(1)
		go func(m aiops.IncidentMember) {
			defer wg.Done()
			v, err := pods.PodSeries(ctx, clusterID, m.Namespace, m.Name, metrics.PodMetricMemory, w)
			mu.Lock()
			out[m.EntityKey] = podLane{view: v, err: err}
			mu.Unlock()
		}(m)
	}
	wg.Wait()
	return out
}

// fillPodLane Pod 一环：有上限画内存占上限的百分比，没有上限画字节
func fillPodLane(lane *model.ChainLane, got podLane, fetched bool, index func(time.Time) *int) {
	switch {
	case !fetched:
		lane.Status, lane.Reason = "unavailable", model.ChainReasonNoPodMetrics
		return
	case got.err != nil:
		lane.Status, lane.Reason = "unavailable", reasonOf(got.err)
		return
	case got.view == nil || len(got.view.Points) == 0:
		lane.Status, lane.Reason = "unavailable", model.ChainReasonNoPodMetrics
		return
	}
	byLimit := got.view.Limit != nil
	lane.Metric = &model.ChainMetric{Key: model.ChainMetricPodMemory, Unit: model.PodUnitBytes}
	if byLimit {
		lane.Metric = &model.ChainMetric{Key: model.ChainMetricPodMemoryLimit, Unit: "percent"}
	}
	for _, p := range got.view.Points {
		at, err := time.Parse(time.RFC3339, p.At)
		if err != nil {
			continue
		}
		i := index(at)
		if i == nil {
			continue
		}
		v := p.Value
		if byLimit {
			if p.LimitRatio == nil {
				continue
			}
			v = *p.LimitRatio
		}
		lane.Values[*i] = &v
	}
}

// PodMemorySeries 一个 Pod 一环的内存曲线（与故障链这一行同一份参数，落到同一份缓存）；
// 没有来源或时间轴超过一次能取的格数时为 nil
func PodMemorySeries(ctx context.Context, pods PodSeriesReader, clusterID string, lane *model.ChainLane, c *model.IncidentChain) (*model.PodSeriesView, error) {
	if pods == nil {
		return nil, nil
	}
	from, err1 := time.Parse(time.RFC3339, c.Window.From)
	to, err2 := time.Parse(time.RFC3339, c.Window.To)
	step := time.Duration(c.Window.StepSeconds) * time.Second
	if err1 != nil || err2 != nil || step <= 0 || int(to.Sub(from)/step)+1 > command.MaxPodSeriesPoints {
		return nil, nil
	}
	w := podmetrics.Window{From: from, To: to.Add(step), Step: step}
	return pods.PodSeries(ctx, clusterID, lane.Entity.Namespace, lane.Entity.Name, metrics.PodMetricMemory, w)
}
