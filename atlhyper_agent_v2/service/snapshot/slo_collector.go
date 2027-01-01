// Package snapshot SLO 多窗口数据采集
//
// 本文件实现 SLO 多窗口缓存逻辑：
//   - 5 个窗口各有独立的缓存 TTL
//   - 顺序执行查询以避免 ClickHouse 资源竞争
//   - 每个窗口独立 3 分钟超时
//
// 窗口集对齐两件事：
//  1. Google SRE 的多窗口燃烧率需要 1h / 6h / 24h / 3d 四档
//  2. ClickHouse TTL 是 7 天，30d 窗口永远查不到数据 —— 留着只会让页面显示假的空值
package snapshot

import (
	"AtlHyper/atlhyper_agent_v2/repository"
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_agent_v2/service/probededuct"
	"AtlHyper/model_v3/slo"
)

// sloWindowConfig 窗口配置
type sloWindowConfig struct {
	key      string
	since    time.Duration
	bucket   time.Duration
	cacheTTL time.Duration
}

// sloWindowConfigs 窗口配置列表。
//
// 前四个是燃烧率窗口（Google SRE：1h>14.4× 呼叫 / 6h>6× 工单 / 24h>3× 关注 / 3d>1× 观察），
// 7d 是页面上能选的最长查看范围（受 ClickHouse TTL 限制）。
// 缓存 TTL 按窗口长度递增：短窗口要及时，长窗口没必要频繁重算。
// 长度与格宽取共享的窗口定义（Master 按同一份格宽画按时间的分布）。
var sloWindowConfigs = []sloWindowConfig{
	sloWindow("1h", time.Minute),
	sloWindow("6h", 5*time.Minute),
	sloWindow("24h", 10*time.Minute),
	sloWindow("3d", 30*time.Minute),
	sloWindow("7d", time.Hour),
}

func sloWindow(key string, cacheTTL time.Duration) sloWindowConfig {
	return sloWindowConfig{key: key, since: slo.WindowDuration(key), bucket: slo.WindowBucket(key), cacheTTL: cacheTTL}
}

// emptyWindowTTL 一个样本都没有时隔多久再查（多半是采集器还没起来）
const emptyWindowTTL = 5 * time.Minute

// freshFor 这一档的结果缓存多久。数据还不满窗口时（刚装好）按已有的多少缩短：长窗口查的也只是那一点数据，
// 照满的缓存一小时，装好后的头一个小时页面上就一直是第一分钟的样子
func (wc sloWindowConfig) freshFor(data *slo.SLOWindowData) time.Duration {
	if data == nil || data.Coverage == nil {
		return wc.cacheTTL
	}
	if len(data.Current) == 0 && len(data.Coverage.IdleBackends) == 0 {
		return min(wc.cacheTTL, emptyWindowTTL)
	}
	first, last := data.Coverage.FirstAt, data.Coverage.LastAt
	if first == nil || last == nil {
		return wc.cacheTTL
	}
	return min(wc.cacheTTL, max(time.Minute, last.Sub(*first)/10))
}

// collectSLOWindows 采集多窗口 SLO 数据
func (s *snapshotService) collectSLOWindows(ctx context.Context, now time.Time) map[string]*slo.SLOWindowData {
	if s.sloWindowCaches == nil {
		s.sloWindowCaches = make(map[string]*sloWindowCache)
	}

	result := make(map[string]*slo.SLOWindowData, len(sloWindowConfigs))

	// 顺序执行每个窗口查询（不再并发）
	// 原因: Linkerd gauge 查询在大窗口下需要 30-60 秒，
	// 3 个窗口并发会导致 ClickHouse 资源竞争 → 全部超时。
	// 窗口有独立 TTL 缓存，大部分调用直接命中缓存，不会阻塞。
	for _, wc := range sloWindowConfigs {
		// 检查缓存
		if cache, ok := s.sloWindowCaches[wc.key]; ok && now.Sub(cache.fetchedAt) < wc.freshFor(cache.data) {
			result[wc.key] = cache.data
			continue
		}

		data := s.fetchSLOWindow(ctx, wc)
		if data != nil {
			s.sloWindowCaches[wc.key] = &sloWindowCache{data: data, fetchedAt: now}
			result[wc.key] = data
		}
	}

	if len(result) == 0 {
		return nil
	}
	return result
}

// fetchSLOWindow 获取单个窗口的 SLO 数据（独立 3 分钟超时，从 ctx 派生：关停即取消）。
// 三条查询任一失败就返回 nil：残缺的结果不进缓存（长窗口缓存一小时）
func (s *snapshotService) fetchSLOWindow(ctx context.Context, wc sloWindowConfig) *slo.SLOWindowData {
	windowCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	current, coverage, err := s.dashboardRepo.ListIngressSLO(windowCtx, wc.since)
	if err != nil {
		log.Warn("SLO 窗口 current 查询失败", "window", wc.key, "err", err)
		return nil
	}

	s.applyRouteHostnames(windowCtx, current)

	previous, err := s.dashboardRepo.ListIngressSLOPrevious(windowCtx, wc.since)
	if err != nil {
		log.Warn("SLO 窗口 previous 查询失败", "window", wc.key, "err", err)
		return nil
	}
	history, err := s.dashboardRepo.GetIngressSLOHistory(windowCtx, wc.since, wc.bucket)
	if err != nil {
		log.Warn("SLO 窗口 history 查询失败", "window", wc.key, "err", err)
		return nil
	}
	history = s.subtractProbes(windowCtx, wc, current, previous, history)

	// 服务网格 SLO 已移除：SLO 只做 ingress 外部视角，
	// 服务间调用质量由 APM 承担。
	return &slo.SLOWindowData{
		Current:  current,
		Previous: previous,
		History:  history,
		Coverage: coverage,
	}
}

// subtractProbes 当前与上一周期、历史曲线都扣掉 AtlHyper 自己的外部探测
// （次数与延迟分布，见 probededuct.SubtractProbeResponses / SubtractProbeHistory）。
// 探测次数或路由查不到时不扣、记日志：SLO 主数据照常给（扣不扣差的是探测那几次）；
// 耗时查不到时只扣次数
func (s *snapshotService) subtractProbes(ctx context.Context, wc sloWindowConfig, current, previous []slo.IngressSLO, history []slo.SLOHistoryPoint) []slo.SLOHistoryPoint {
	if s.probeCounter == nil || s.routeRepo == nil {
		return history
	}
	backends, err := s.routeRepo.GetHostBackends(ctx)
	if err != nil {
		log.Warn("读路由失败，SLO 没扣探测请求", "window", wc.key, "err", err)
		return history
	}
	bounds := probededuct.LatencyBounds(slices.Concat(current, previous), history)
	// 历史用当前窗口的条目对域名：先扣历史（条目的 ServiceKey 不会变，扣次数不影响对应关系）
	if slotCounts, err := s.probeCounter.ResponsesBySlot(ctx, wc.since, wc.bucket); err != nil {
		log.Warn("查各段的探测次数失败，SLO 历史没扣探测请求", "window", wc.key, "err", err)
	} else {
		slotDurations, err := s.probeCounter.Durations(ctx, wc.since, false, bounds, wc.bucket)
		if err != nil {
			log.Warn("查各段的探测耗时失败，SLO 历史只扣次数", "window", wc.key, "err", err)
		}
		history = probededuct.SubtractProbeHistory(history, current, slotCounts, slotDurations, backends, wc.bucket)
	}
	for _, part := range []struct {
		items    []slo.IngressSLO
		previous bool
	}{{current, false}, {previous, true}} {
		counts, err := s.probeCounter.CountResponses(ctx, wc.since, part.previous)
		if err != nil {
			log.Warn("查探测次数失败，SLO 没扣探测请求", "window", wc.key, "previous", part.previous, "err", err)
			continue
		}
		var byHost map[string]repository.ProbeDurations
		if d, err := s.probeCounter.Durations(ctx, wc.since, part.previous, bounds, 0); err != nil {
			log.Warn("查探测耗时失败，SLO 延迟分布没扣探测请求", "window", wc.key, "previous", part.previous, "err", err)
		} else {
			byHost = make(map[string]repository.ProbeDurations, len(d))
			for slot, v := range d {
				byHost[slot.Host] = v
			}
		}
		probededuct.SubtractProbeResponses(part.items, counts, byHost, backends, wc.since)
	}
	return history
}

// applyRouteHostnames 用路由映射把 IngressSLO 的 DisplayName 从 serviceKey
// 替换为对外域名（如 "shop/gateway" → "shop-api.example.com"）。
//
// 为什么在 service 层做而不是 SQL 层：
//
//	域名来自 K8s 路由资源，指标来自 ClickHouse —— 两个不同数据源的组合是
//	service 层的职责。repository 只应关心自己那一个数据源，让 SLO 的 SQL
//	去查 K8s 会破坏分层。
//
// 查不到映射的服务保留 serviceKey 作为 DisplayName —— 有值总比空白好，
// 且能一眼看出"这个服务没有对外路由"（可能是内部服务或路由配置遗漏）。
func (s *snapshotService) applyRouteHostnames(ctx context.Context, items []slo.IngressSLO) {
	if len(items) == 0 || s.routeRepo == nil {
		return
	}
	hostMap, err := s.routeRepo.GetServiceHostMap(ctx)
	if err != nil || len(hostMap) == 0 {
		return // 映射不可用时静默保留 serviceKey，不影响 SLO 主数据
	}
	for i := range items {
		if host, ok := hostMap[items[i].ServiceKey]; ok && host != "" {
			items[i].DisplayName = host
		}
	}
}
