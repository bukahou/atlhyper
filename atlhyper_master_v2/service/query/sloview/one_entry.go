package sloview

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/slo"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// oneEntry 看一个入口要的：目标、背后的后端、它看到的快照（长窗口见 longWindows）
type oneEntry struct {
	target *model.SLOTargetSpec
	keys   map[string]bool
	snap   *cluster.OTelSnapshot
	long   *longWindows
	entry  slo.Entry
}

func (v view) oneEntry(ctx context.Context, clusterID, host, timeRange string) (*oneEntry, error) {
	targetMap, err := v.loadTargetMap(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 SLO 目标: %w", err)
	}
	e := &oneEntry{target: resolveTarget(targetMap, host)}
	mappings, err := v.src.GetSLORouteMappingsByDomain(ctx, clusterID, host)
	if err != nil {
		return nil, fmt.Errorf("读路由映射: %w", err)
	}
	snap, err := v.src.GetOTelSnapshot(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 OTel 快照: %w", err)
	}
	own := map[string]model.SLOTargetResponse{}
	if t, ok := targetMap[host]; ok {
		own[host] = t
	}
	if e.long, err = v.longWindows(ctx, clusterID, snap, timeRange, own); err != nil {
		return nil, err
	}

	// 域名 → 后端：长窗口不在快照里，按快照最长的一档认
	lookup := timeRange
	if slomodel.IsLongWindow(timeRange) {
		lookup = slomodel.Windows[len(slomodel.Windows)-1]
	}
	var windowed, recent []slomodel.IngressSLO
	if snap != nil {
		recent = snap.SLOIngress
		if w := snap.SLOWindows[lookup]; w != nil {
			windowed = w.Current
		}
	}
	e.keys = ServiceKeysForDomain(host, IngressForLookup(windowed, recent), mappings)
	e.entry = slo.Entry{Host: host, Backends: make([]string, 0, len(e.keys))}
	for key := range e.keys {
		e.entry.Backends = append(e.entry.Backends, key)
	}
	e.snap = e.long.snapshot(snap, e.entry)
	return e, nil
}

// Latency GET /api/v2/slo/domains/latency 与 AI 的 query_slo 共用：一个入口在查看窗口里的延迟、状态码分布与按后端拆开的 5xx。
// 7 天以内的这一档没有数据时退回最近 5 分钟；长窗口不退（那不是这段时间的），平均延迟没存，不给
func Latency(ctx context.Context, src Source, clusterID, host, timeRange string, page func(ref string) string) (*model.LatencyDistributionResponse, error) {
	e, err := view{src: src}.oneEntry(ctx, clusterID, host, timeRange)
	if err != nil {
		return nil, err
	}
	var items []slomodel.IngressSLO
	if e.snap != nil {
		if w := e.snap.SLOWindows[timeRange]; w != nil {
			items = w.Current
		}
		if len(items) == 0 && !slomodel.IsLongWindow(timeRange) {
			items = e.snap.SLOIngress
		}
	}
	resp := LatencyDistribution(host, items, e.keys, page)
	if slomodel.IsLongWindow(timeRange) {
		resp.AvgLatencyMs = nil
	}
	return &resp, nil
}
