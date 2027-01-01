package tools

import (
	"context"
	"fmt"
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// capacity.go 容量工具的结果：预测、全集群被限流的排名、一直贴着内存上限的容器

type capacityItem struct {
	Key             string            `json:"key"`
	Kind            string            `json:"kind"`
	Subject         string            `json:"subject"`
	Mount           string            `json:"mount,omitempty"`
	NowPct          float64           `json:"nowPct"`
	NowSource       string            `json:"nowSource"`
	FullPct         float64           `json:"fullPct"`
	WeeklyGrowthPct *float64          `json:"weeklyGrowthPct"`
	DataDays        int               `json:"dataDays"`
	Eta             model.CapacityEta `json:"eta"`
	// Jumps 一次性的跳变（不算进涨速）
	Jumps []model.CapacityJump `json:"jumps,omitempty"`
}

func queryCapacity(ctx context.Context, src CapacityReader, clusterID string) (string, error) {
	page, err := src.Forecasts(ctx, clusterID)
	if err != nil {
		return "", fmt.Errorf("读容量预测失败: %w", err)
	}
	items := make([]capacityItem, 0, len(page.Items))
	first := page.Summary.First
	hidden := hiddenOf(ctx)
	visible := page.Items
	if !hidden.IsEmpty() {
		// 名单命名空间里的卷在读到时就去掉，「最先用完的」按留下的重新认
		visible = slices.DeleteFunc(slices.Clone(page.Items), func(it model.CapacityForecast) bool { return hidden.HasNamespace(it.Subject.Namespace) })
		if len(visible) != len(page.Items) {
			first = model.FirstToRunOut(visible)
		}
	}
	for _, it := range visible {
		subject := it.Subject.Name
		if it.Subject.Namespace != "" {
			subject = it.Subject.Namespace + "/" + it.Subject.Name
		}
		items = append(items, capacityItem{Key: it.Key, Kind: it.Kind, Subject: subject, Mount: it.Mount, NowPct: it.NowPct, NowSource: it.NowSource, FullPct: it.FullPct,
			WeeklyGrowthPct: it.WeeklyGrowthPct, DataDays: it.Days, Eta: it.Eta, Jumps: it.Jumps})
	}
	throttled, err := throttledForModel(ctx, src, clusterID)
	if err != nil {
		return "", err
	}
	p := page.Params
	return marshal(map[string]any{
		"computedAt": page.ComputedAt, "first": first, "items": items,
		"basis": map[string]any{"historyDays": p.HistoryDays, "minDays": p.MinDays, "horizonDays": p.HorizonDays, "diskFullPct": p.DiskFullPct,
			"jumpMinPct": p.JumpMinPct, "jumpFactor": p.JumpFactor},
		"requestedMemoryPct": page.Summary.RequestedPct,
		"throttled":          throttled, "memoryNearLimit": nearLimitForModel(ctx, page.NearLimit),
	})
}

// maxThrottledListed 被限流的排名交给模型几个
const maxThrottledListed = 20

// throttledForModel 全集群被限流的排名（名单命名空间里的去掉）
func throttledForModel(ctx context.Context, src CapacityReader, clusterID string) (map[string]any, error) {
	ranking, err := src.Throttled(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读被限流的排名失败: %w", err)
	}
	if ranking.ComputedAt == "" {
		return map[string]any{"note": "还没算过（主控启动一两分钟后算第一次）：不知道，不是没有被限流的"}, nil
	}
	hidden := hiddenOf(ctx)
	items := []map[string]any{}
	hiddenCount := 0
	for _, it := range ranking.Items {
		if hidden.HasNamespace(it.Workload.Namespace) {
			hiddenCount++
			continue
		}
		if len(items) < maxThrottledListed {
			items = append(items, map[string]any{"kind": it.Workload.Kind, "namespace": it.Workload.Namespace, "name": it.Workload.Name, "container": it.Container,
				"cpuLimit": it.Limit, "pct": it.Pct, "minutes": it.Minutes, "worstPod": it.Pod})
		}
	}
	return map[string]any{"computedAt": ranking.ComputedAt, "window": "computedAt 之前的一天", "items": items, "total": ranking.Total - hiddenCount}, nil
}

// nearLimitForModel 内存一直贴着上限的容器，与容量页同一份（名单命名空间里的去掉）
func nearLimitForModel(ctx context.Context, near model.CapacityNearLimit) map[string]any {
	hidden := hiddenOf(ctx)
	items := []aiops.MemoryNearLimit{}
	for _, it := range near.Items {
		if !hidden.HasNamespace(it.Namespace) {
			items = append(items, it)
		}
	}
	return map[string]any{"items": items, "total": near.Total - (len(near.Items) - len(items)),
		"basis": fmt.Sprintf("十分钟里最低也用到上限的 %d%% 以上、已经 %d 个小时以上", near.Percent, near.Hours)}
}
