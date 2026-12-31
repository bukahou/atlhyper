package command

import (
	"context"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_agent_v2/querytrack"
	"AtlHyper/atlhyper_agent_v2/repository"
	chquery "AtlHyper/atlhyper_agent_v2/repository/ch/query"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
	"AtlHyper/model_v3/slo"
)

// historyHours 各台机器、各网址按小时的统计要用的几处来源
type historyHours struct {
	repo   repository.HistoryHoursRepository
	routes repository.RouteRepository  // 哪些域名转到哪个后端
	probes repository.ProbeSlotCounter // 自己探测了几次，从入口的请求数里扣掉
}

// WithHistoryHours 按整点小时统计机器与网址（query_metrics 的 hour_stats 子动作）
func WithHistoryHours(repo repository.HistoryHoursRepository, routes repository.RouteRepository, probes repository.ProbeSlotCounter) Option {
	return func(s *commandService) { s.history = &historyHours{repo: repo, routes: routes, probes: probes} }
}

// metricHours 机器与网址按小时的统计（参数已由 Validate 校验）。个数先数：之后读到的只会不少于它
func (s *commandService) metricHours(ctx context.Context, p command.HourStatsParams) (any, error) {
	if s.history == nil {
		return nil, errClickHouseNotConfigured
	}
	if p.Background {
		ctx = querytrack.NobodyWaiting(ctx)
	}
	out := &history.HourStats{Scheme: history.Scheme}
	for _, r := range p.Ranges {
		if err := s.history.add(ctx, out, r, p); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (h *historyHours) add(ctx context.Context, out *history.HourStats, r command.HourRange, p command.HourStatsParams) error {
	if slices.Contains(p.Parts, history.PartMachineCounts) {
		counts, err := h.repo.MachineCounts(ctx, r)
		if err != nil {
			return err
		}
		out.MachineCounts = append(out.MachineCounts, counts...)
	}
	if slices.Contains(p.Parts, history.PartSiteCounts) {
		counts, err := h.repo.SiteCounts(ctx, r)
		if err != nil {
			return err
		}
		out.SiteCounts = append(out.SiteCounts, counts...)
	}
	if slices.Contains(p.Parts, history.PartMachines) {
		hours, cut, err := h.repo.MachineHours(ctx, r, p.Background)
		if err != nil {
			return err
		}
		out.Machines, out.Truncated = append(out.Machines, hours...), out.Truncated || cut
	}
	if slices.Contains(p.Parts, history.PartSites) {
		sites, err := h.sites(ctx, r)
		if err != nil {
			return err
		}
		out.Sites = append(out.Sites, sites...)
	}
	return nil
}

// sites 各后端一小时的请求，扣掉自己的探测，带上那时候转到它的域名。
// 路由或探测查不到时整个算失败：存下来就改不了了，不存没扣的
func (h *historyHours) sites(ctx context.Context, r command.HourRange) ([]history.SiteHour, error) {
	points, err := h.repo.SiteHours(ctx, r)
	if err != nil || len(points) == 0 {
		return nil, err
	}
	backends, err := h.routes.GetHostBackends(ctx)
	if err != nil {
		return nil, fmt.Errorf("读路由: %w", err)
	}
	var items []slo.IngressSLO
	for _, pt := range points {
		if !slices.ContainsFunc(items, func(it slo.IngressSLO) bool { return it.ServiceKey == pt.ServiceKey }) {
			items = append(items, slo.IngressSLO{ServiceKey: pt.ServiceKey})
		}
	}
	rng := repository.ProbeRange{From: r.From, To: r.To}
	probed, err := h.probes.ResponsesInRange(ctx, rng, time.Hour)
	if err != nil {
		return nil, fmt.Errorf("查探测次数: %w", err)
	}
	took, err := h.probes.DurationsInRange(ctx, rng, chquery.LatencyBounds(nil, points), time.Hour)
	if err != nil {
		return nil, fmt.Errorf("查探测耗时: %w", err)
	}
	points = chquery.SubtractProbeHistory(points, items, probed, took, backends, time.Hour)
	hosts := map[string][]string{}
	for host, keys := range backends {
		for _, key := range keys {
			hosts[key] = append(hosts[key], host)
		}
	}
	out := make([]history.SiteHour, 0, len(points))
	for _, pt := range points {
		slices.Sort(hosts[pt.ServiceKey])
		out = append(out, history.SiteHour{Hour: pt.Timestamp.Unix(), Backend: pt.ServiceKey, Hosts: hosts[pt.ServiceKey],
			Requests: pt.TotalRequests, Errors: pt.TotalErrors, ClientErrors: pt.ClientErrors, Latency: history.SiteLatencyOf(pt.LatencyBuckets)})
	}
	slices.SortFunc(out, history.CompareSites)
	return out, nil
}
