// Package sloview SLO 入口页的组装（查询层，只读）：入口列表、单个入口、入口的历史。
// 数据来自快照里的入口 SLO（按窗口预聚合）、路由映射与 SLO 目标；网关只管参数与响应。
package sloview

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/slo"
	"AtlHyper/common/logger"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// Source 组装用到的数据（service.Query 满足）
type Source interface {
	GetOTelSnapshot(ctx context.Context, clusterID string) (*cluster.OTelSnapshot, error)
	GetOTelTimeline(ctx context.Context, clusterID string, since time.Time) ([]cluster.OTelEntry, error)
	GetSLOAllDomains(ctx context.Context, clusterID string) ([]string, error)
	GetSLORouteMappingByServiceKey(ctx context.Context, clusterID, serviceKey string) (*model.SLORouteMapping, error)
	GetSLORouteMappingsByDomain(ctx context.Context, clusterID, domain string) ([]*model.SLORouteMapping, error)
	GetSLOTargets(ctx context.Context, clusterID string) ([]model.SLOTargetResponse, error)
}

// SLO 状态常量（来源: model_v3.HealthStatus，避免裸字符串硬编码）
const (
	statusHealthy  = string(model_v3.HealthStatusHealthy)
	statusWarning  = string(model_v3.HealthStatusWarning)
	statusCritical = string(model_v3.HealthStatusCritical)
	statusUnknown  = string(model_v3.HealthStatusUnknown)
)

var sloLog = logger.Module("SLO-View")

// view 一次组装：带着数据来源
type view struct {
	src Source
}

// buildTargetMap 构建 域名 → 目标 的映射。
//
// 一个域名只有一个 SLO 目标（固定窗口 + 可用率 + 延迟），
// 不再按查看范围分成三套 —— 页面上的时间切换只影响图表画多长，不改变目标。
func buildTargetMap(targets []model.SLOTargetResponse) map[string]model.SLOTargetResponse {
	result := make(map[string]model.SLOTargetResponse, len(targets))
	for _, t := range targets {
		result[t.Host] = t
	}
	return result
}

// ==================== 域名列表 ====================

// ──────────────────────────────────────────────────────────────
// SLO 目标与燃烧率
// ──────────────────────────────────────────────────────────────

// defaultTarget 未配置目标时的兜底。
// 99% / 300ms / 7 天窗口 —— 7 天对齐 ClickHouse 的 TTL，更长的窗口没有数据。
// loadTargetMap 读取集群的 SLO 目标；读失败要报错，⛔ 不能悄悄按默认目标判定
func (v view) loadTargetMap(ctx context.Context, clusterID string) (map[string]model.SLOTargetResponse, error) {
	targets, err := v.src.GetSLOTargets(ctx, clusterID)
	if err != nil {
		sloLog.Warn("读取 SLO 目标失败", "cluster", clusterID, "err", err)
		return nil, err
	}
	return buildTargetMap(targets), nil
}

// noRequestsBudget 这段时间没有请求的入口：没有失败的请求，预算没有消耗
const noRequestsBudget = 100

func defaultTarget() *model.SLOTargetSpec {
	return &model.SLOTargetSpec{Availability: 99.0, P95Latency: 300, WindowDays: 7}
}

// resolveTarget 取该域名的 SLO 目标；没配过就用默认值。
func resolveTarget(targetMap map[string]model.SLOTargetResponse, key string) *model.SLOTargetSpec {
	if t, ok := targetMap[key]; ok {
		spec := &model.SLOTargetSpec{
			Availability: t.AvailabilityTarget,
			P95Latency:   t.P95LatencyTarget,
			WindowDays:   t.WindowDays,
		}
		if spec.WindowDays <= 0 {
			spec.WindowDays = defaultTarget().WindowDays
		}
		return spec
	}
	return defaultTarget()
}

// burnRateWindows 计算燃烧率的四个窗口，顺序即展示顺序（短窗口在前，越靠前越紧急）。
var burnRateWindows = []string{"1h", "6h", "24h", "3d"}

// buildBudget 组装错误预算与多窗口燃烧率。
//
// 每个窗口的错误率取自 Agent 预聚合的同名窗口 —— Master 不连 ClickHouse，
// 窗口数据必须由 Agent 提供。缺某个窗口时那一档不出现，而不是填 0
// （填 0 会让"没数据"看起来像"很健康"）。
func buildBudget(otel *cluster.OTelSnapshot, serviceKey string, cur *model.SLOMetrics, target *model.SLOTargetSpec) *model.SLOBudget {
	if cur == nil || target == nil {
		return nil
	}

	budget := slo.CalculateErrorBudget(cur.TotalRequests, cur.BadRequests, target.Availability)
	out := &model.SLOBudget{
		RemainingPct:   budget.RemainingPct,
		AllowedEvents:  budget.AllowedEvents,
		ConsumedEvents: budget.ConsumedEvents,
	}

	if otel != nil && otel.SLOWindows != nil {
		for _, w := range burnRateWindows {
			win, ok := otel.SLOWindows[w]
			if !ok || win == nil {
				continue
			}
			for _, ing := range win.Current {
				if ing.ServiceKey != serviceKey {
					continue
				}
				out.BurnRates = append(out.BurnRates, slo.BuildBurnRateWindow(w, ing.ErrorRate, target.Availability))
				break
			}
		}
	}

	// ETA 用最长窗口的燃烧率 —— 短窗口的尖刺不代表趋势
	if n := len(out.BurnRates); n > 0 {
		out.ExhaustHours = slo.EstimateExhaustHours(out.RemainingPct, out.BurnRates[n-1].Rate, target.WindowDays)
	}
	return out
}

// IngressForLookup 选反查用的服务列表：优先当前查询窗口，其次 5 分钟列表。
//
// SLOIngress 固定是 5 分钟窗口，低流量服务随时会从里面消失 —— 实测凌晨时段
// 它只剩正在被访问的那一个服务，导致其余域名反查失败、历史图与延迟分布全空。
// 查 24h 窗口就该用 24h 窗口的服务列表。
func IngressForLookup(windowed, recent []slomodel.IngressSLO) []slomodel.IngressSLO {
	if len(windowed) > 0 {
		return windowed
	}
	return recent
}

// ServiceKeysForDomain 域名 → serviceKey 集合。
//
// 与 fallbackDomainName 是一对：那个把 serviceKey 变成展示用的真实域名，
// 这个把域名变回查询用的 serviceKey。
//
// 三级回退：
//  1. 路由映射表（一个域名可能挂多个后端，路径分流时才有多条）
//  2. 表为空时从快照的 SLOIngress 按 DisplayName 反查 —— 当前集群走 Gateway API，
//     RouteUpdater 还在读 Ingress 所以表一直是空的
//  3. 都查不到就原样返回，宁可查出空数据也不要因为查不到而报错
//
// 少了第 2 级，改用真实域名展示之后历史图与延迟分布就全都查不到数据。
func ServiceKeysForDomain(host string, ingress []slomodel.IngressSLO, mappings []*model.SLORouteMapping) map[string]bool {
	keys := make(map[string]bool)
	for _, m := range mappings {
		if m != nil && m.ServiceKey != "" {
			keys[m.ServiceKey] = true
		}
	}
	if len(keys) > 0 {
		return keys
	}

	for i := range ingress {
		if ingress[i].MatchesHost(host) {
			keys[ingress[i].ServiceKey] = true
		}
	}
	if len(keys) == 0 {
		keys[host] = true
	}
	return keys
}

// buildDomainFromIngress 从 IngressSLO 构建 DomainSLO
func (v view) buildDomainFromIngress(ctx context.Context, clusterID string, ing slomodel.IngressSLO, timeRange string, targetMap map[string]model.SLOTargetResponse) model.DomainSLO {
	host := fallbackDomainName(ing)
	domain := model.DomainSLO{
		Host:   host,
		Target: resolveTarget(targetMap, host),
		Status: statusUnknown,
		Trend:  "stable",
	}

	// 获取路由映射元信息
	mapping, err := v.src.GetSLORouteMappingByServiceKey(ctx, clusterID, ing.ServiceKey)
	if err != nil {
		sloLog.Warn("读取路由映射失败，域名缺少 Ingress 元信息", "serviceKey", ing.ServiceKey, "err", err)
	}
	if mapping != nil {
		domain.IngressName = mapping.IngressName
		domain.Namespace = mapping.Namespace
		domain.TLS = mapping.TLS
	}

	// 转换 IngressSLO → SLOMetrics
	domain.Current = ingressToSLOMetrics(ing)

	// 计算状态（无请求时视为 unknown，避免 availability=0 误判为 critical）
	if domain.Current != nil && ing.TotalRequests > 0 {
		domain.Status = slo.DetermineStatus(domain.Current.Availability, domain.Target.Availability,
			domain.Current.P95Latency, domain.Target.P95Latency)
		domain.ErrorBudget = slo.CalculateErrorBudget(domain.Current.TotalRequests, domain.Current.BadRequests, domain.Target.Availability).RemainingPct
	}

	return domain
}

// ==================== V2: 按真实域名分组 ====================

// DomainsV2 GET /api/v2/slo/domains/v2
// Domains 入口列表：每个域名的现状、目标、预算、燃烧率、状态格，与汇总。timeRange 须是预先算好的窗口（网关已校验）
func Domains(ctx context.Context, src Source, clusterID, timeRange string) (*model.SLODomainsResponseV2, error) {
	v := view{src: src}

	// 从 OTelSnapshot 获取当前 SLO 数据
	otel, err := v.src.GetOTelSnapshot(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 OTel 快照: %w", err)
	}

	// 优先从 SLOWindows[timeRange] 获取数据
	var currentIngress, previousIngress []slomodel.IngressSLO
	if otel != nil && otel.SLOWindows != nil {
		if w, ok := otel.SLOWindows[timeRange]; ok {
			currentIngress = w.Current
			previousIngress = w.Previous
		}
	}
	// 回退: 无窗口数据时使用 5min SLOIngress
	if len(currentIngress) == 0 && otel != nil {
		currentIngress = otel.SLOIngress
	}

	// 构建 ServiceKey → IngressSLO 映射
	ingressMap := make(map[string]slomodel.IngressSLO)
	for _, ing := range currentIngress {
		ingressMap[ing.ServiceKey] = ing
	}

	// 构建上期映射
	previousMap := make(map[string]slomodel.IngressSLO)
	for _, ing := range previousIngress {
		previousMap[ing.ServiceKey] = ing
	}

	// 获取所有真实域名
	domainNames, err := v.src.GetSLOAllDomains(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读域名列表: %w", err)
	}

	targetMap, err := v.loadTargetMap(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 SLO 目标: %w", err)
	}

	var domainResponses []model.DomainSLOResponseV2

	if len(domainNames) == 0 && len(currentIngress) > 0 {
		// 路由映射为空，回退到按 ServiceKey 分组（与 V1 Domains 一致）
		for _, ing := range currentIngress {
			prev := previousMap[ing.ServiceKey]
			domainResponses = append(domainResponses, v.buildDomainSLOV2Fallback(ing, prev, timeRange, targetMap, otel))
		}
	} else {
		for _, domainName := range domainNames {
			domainResponses = append(domainResponses, v.buildDomainSLOV2(ctx, clusterID, domainName, timeRange, targetMap, ingressMap, previousMap, otel))
		}
	}

	// 平均只算这段时间有请求的入口：没有数据的入口既不是 0% 也不是 100%
	var totalAvail, totalBudget, totalRPS float64
	var healthyCount, warningCount, criticalCount, withData int
	for _, domainResp := range domainResponses {
		if domainResp.Summary != nil {
			totalAvail += domainResp.Summary.Availability
			totalRPS += domainResp.Summary.RequestsPerSec
			totalBudget += domainResp.ErrorBudgetRemaining
			withData++
		}

		switch domainResp.Status {
		case statusHealthy:
			healthyCount++
		case statusWarning:
			warningCount++
		case statusCritical:
			criticalCount++
		}
	}

	var avgAvail, avgBudget *float64
	if withData > 0 {
		a, b := totalAvail/float64(withData), totalBudget/float64(withData)
		avgAvail, avgBudget = &a, &b
	}

	// Ingress 后端服务总数（SLO 只做入口视角，服务网格已移除）
	var totalServices int
	if otel != nil {
		totalServices = len(otel.SLOIngress)
	}

	if domainResponses == nil {
		domainResponses = []model.DomainSLOResponseV2{}
	}
	withBars(domainResponses, otel, time.Now())

	resp := model.SLODomainsResponseV2{
		Window:        timeRange,
		WindowOptions: model.SLOWindowOptions,
		Domains:       domainResponses,
		Summary: model.SLOSummary{
			TotalServices:   totalServices,
			TotalDomains:    len(domainResponses),
			HealthyCount:    healthyCount,
			WarningCount:    warningCount,
			CriticalCount:   criticalCount,
			AvgAvailability: avgAvail,
			AvgErrorBudget:  avgBudget,
			TotalRPS:        totalRPS,
		},
	}
	withSummaryExtras(&resp.Summary, domainResponses)
	return &resp, nil
}

// buildDomainSLOV2 构建单个域名的 V2 SLO 信息
func (v view) buildDomainSLOV2(ctx context.Context, clusterID, domain, timeRange string, targetMap map[string]model.SLOTargetResponse, ingressMap, previousMap map[string]slomodel.IngressSLO, otel *cluster.OTelSnapshot) model.DomainSLOResponseV2 {
	resp := model.DomainSLOResponseV2{
		Domain: domain,
		TLS:    true,
		Status: statusUnknown,
	}

	// 获取该域名下的所有路由映射
	mappings, err := v.src.GetSLORouteMappingsByDomain(ctx, clusterID, domain)
	if err != nil {
		sloLog.Error("获取路由映射失败", "domain", domain, "err", err)
		return resp
	}

	if len(mappings) > 0 {
		resp.TLS = mappings[0].TLS
	}

	// 按 service_key 分组
	serviceKeyGroups := make(map[string][]*model.SLORouteMapping)
	for _, mapping := range mappings {
		serviceKeyGroups[mapping.ServiceKey] = append(serviceKeyGroups[mapping.ServiceKey], mapping)
	}

	// 汇总变量
	var totalRequests, errorRequests int64
	var totalRPS float64
	var weightedP95Sum, weightedP99Sum float64
	var domainItems []slomodel.IngressSLO // 域名下各服务的数：分位数按它们的延迟桶相加后取
	serviceCount := 0

	for serviceKey, groupMappings := range serviceKeyGroups {
		primaryMapping := groupMappings[0]

		var paths []string
		for _, m := range groupMappings {
			paths = append(paths, m.PathPrefix)
		}

		// 从 OTelSnapshot 获取该 service 的指标
		ing, hasData := ingressMap[serviceKey]

		serviceSLO := model.ServiceSLO{
			ServiceKey:  serviceKey,
			ServiceName: primaryMapping.ServiceName,
			ServicePort: primaryMapping.ServicePort,
			Namespace:   primaryMapping.Namespace,
			Paths:       paths,
			IngressName: primaryMapping.IngressName,
			Target:      resolveTarget(targetMap, domain), // 目标按域名存：入口下每个服务按这个入口的目标判
			Status:      statusUnknown,
		}

		if hasData {
			serviceSLO.Current = ingressToSLOMetrics(ing)

			// 上期数据
			if prevIng, hasPrev := previousMap[serviceKey]; hasPrev {
				serviceSLO.Previous = ingressToSLOMetrics(prevIng)
			}

			// 计算状态（无请求时视为 unknown，避免 availability=0 误判为 critical）
			if ing.TotalRequests > 0 {
				t := serviceSLO.Target
				serviceSLO.Status = slo.DetermineStatus(serviceSLO.Current.Availability, t.Availability,
					serviceSLO.Current.P95Latency, t.P95Latency)
				serviceSLO.ErrorBudget = slo.CalculateErrorBudget(serviceSLO.Current.TotalRequests, serviceSLO.Current.BadRequests, t.Availability).RemainingPct
				serviceSLO.Budget = buildBudget(otel, serviceKey, serviceSLO.Current, t)
			}

			// 汇总
			totalRequests += ing.TotalRequests
			errorRequests += ing.TotalErrors
			totalRPS += ing.RPS
			weightedP95Sum += ing.P95Ms * float64(ing.TotalRequests)
			weightedP99Sum += ing.P99Ms * float64(ing.TotalRequests)
			domainItems = append(domainItems, ing)
			serviceCount++
		}

		resp.Services = append(resp.Services, serviceSLO)

		// 统计最差状态
		if serviceSLO.Status == statusCritical && resp.Status != statusCritical {
			resp.Status = statusCritical
		} else if serviceSLO.Status == statusWarning && resp.Status != statusCritical && resp.Status != statusWarning {
			resp.Status = statusWarning
		} else if serviceSLO.Status == statusHealthy && resp.Status == statusUnknown {
			resp.Status = statusHealthy
		}
	}

	// 域名级别目标
	resp.Target = resolveTarget(targetMap, domain)

	// 域名级别汇总：这段时间没有请求时没有现状数据（可用性不是 0），预算没有消耗
	resp.ErrorBudgetRemaining = noRequestsBudget
	if serviceCount > 0 && totalRequests > 0 {
		// 各服务的延迟桶相加后取分位；桶边界不一样（相加不了）时退回按请求量加权（只是近似）
		p95, p99 := int(weightedP95Sum/float64(totalRequests)), int(weightedP99Sum/float64(totalRequests))
		if q, ok := slomodel.MergedPercentiles(domainItems, 0.95, 0.99); ok {
			p95, p99 = int(q[0]), int(q[1])
		}
		resp.Summary = &model.SLOMetrics{
			Availability:   slo.CalculateAvailability(totalRequests, errorRequests),
			P95Latency:     p95,
			P99Latency:     p99,
			ErrorRate:      slo.CalculateErrorRate(totalRequests, errorRequests),
			RequestsPerSec: totalRPS,
			TotalRequests:  totalRequests,
		}

		resp.Summary.GoodRequests = totalRequests - errorRequests
		resp.Summary.BadRequests = errorRequests
		resp.ErrorBudgetRemaining = slo.CalculateErrorBudget(resp.Summary.TotalRequests, resp.Summary.BadRequests, resp.Target.Availability).RemainingPct

		// 域名可能有多个后端服务：燃烧率取请求最多的那个有数据的服务（按请求数、再按名字排，结果固定；
		// 原来取 map 遍历到的第一个，刷新时数字会跳）。域名级窗口聚合要 Agent 侧支持
		for _, serviceKey := range keysByRequests(serviceKeyGroups, ingressMap) {
			if b := buildBudget(otel, serviceKey, resp.Summary, resp.Target); b != nil {
				resp.Budget = b
				break
			}
		}
	}

	// 域名级别上期汇总
	if len(previousMap) > 0 {
		var prevTotal, prevErrors int64
		var prevRPS, prevWP95, prevWP99 float64
		for serviceKey := range serviceKeyGroups {
			if prevIng, ok := previousMap[serviceKey]; ok {
				prevTotal += prevIng.TotalRequests
				prevErrors += prevIng.TotalErrors
				prevRPS += prevIng.RPS
				prevWP95 += prevIng.P95Ms * float64(prevIng.TotalRequests)
				prevWP99 += prevIng.P99Ms * float64(prevIng.TotalRequests)
			}
		}
		if prevTotal > 0 {
			var pp95, pp99 int
			pp95 = int(prevWP95 / float64(prevTotal))
			pp99 = int(prevWP99 / float64(prevTotal))
			resp.Previous = &model.SLOMetrics{
				Availability:   slo.CalculateAvailability(prevTotal, prevErrors),
				P95Latency:     pp95,
				P99Latency:     pp99,
				ErrorRate:      slo.CalculateErrorRate(prevTotal, prevErrors),
				RequestsPerSec: prevRPS,
				TotalRequests:  prevTotal,
			}
		}
	}

	return resp
}

// fallbackDomainName 路由映射表为空时的域名来源。
//
// Agent 侧的 RouteRepository 已经从 HTTPRoute 解析出真实域名填进 DisplayName，
// 这里直接用即可；只有它缺失（或未解析、等于 ServiceKey）时才退回 ServiceKey。
// 否则页面会显示 "geass-v3/geass-gateway" 而不是 "geass-api.bukahou.com"。
func fallbackDomainName(ing slomodel.IngressSLO) string {
	if ing.DisplayName != "" && ing.DisplayName != ing.ServiceKey {
		return ing.DisplayName
	}
	return ing.ServiceKey
}

// buildDomainSLOV2Fallback 当路由映射为空时，从单个 IngressSLO 直接构建 V2 响应
// 一个服务一个条目，域名取 DisplayName
func (v view) buildDomainSLOV2Fallback(ing slomodel.IngressSLO, prevIng slomodel.IngressSLO, timeRange string, targetMap map[string]model.SLOTargetResponse, otel *cluster.OTelSnapshot) model.DomainSLOResponseV2 {
	resp := model.DomainSLOResponseV2{
		Domain: fallbackDomainName(ing),
		TLS:    true,
		Status: statusUnknown,
	}

	serviceSLO := model.ServiceSLO{
		ServiceKey:  ing.ServiceKey,
		ServiceName: ing.DisplayName,
		// 目标按页面上的域名存（改目标时传的是它），⛔ 不按服务键找
		Target: resolveTarget(targetMap, resp.Domain),
		Status: statusUnknown,
	}

	if ing.TotalRequests > 0 {
		serviceSLO.Current = ingressToSLOMetrics(ing)
	}

	// 上期数据
	if prevIng.TotalRequests > 0 {
		serviceSLO.Previous = ingressToSLOMetrics(prevIng)
	}

	// 计算状态（无请求时视为 unknown，避免 availability=0 误判为 critical）
	if serviceSLO.Current != nil && ing.TotalRequests > 0 {
		t := serviceSLO.Target
		serviceSLO.Status = slo.DetermineStatus(serviceSLO.Current.Availability, t.Availability,
			serviceSLO.Current.P95Latency, t.P95Latency)
		serviceSLO.ErrorBudget = slo.CalculateErrorBudget(serviceSLO.Current.TotalRequests, serviceSLO.Current.BadRequests, t.Availability).RemainingPct
		serviceSLO.Budget = buildBudget(otel, ing.ServiceKey, serviceSLO.Current, t)
	}

	resp.Services = []model.ServiceSLO{serviceSLO}
	resp.Status = serviceSLO.Status
	resp.Summary = serviceSLO.Current
	resp.Previous = serviceSLO.Previous
	resp.Target = serviceSLO.Target
	resp.Budget = serviceSLO.Budget

	resp.ErrorBudgetRemaining = noRequestsBudget
	if serviceSLO.Current != nil {
		resp.ErrorBudgetRemaining = slo.CalculateErrorBudget(serviceSLO.Current.TotalRequests, serviceSLO.Current.BadRequests, serviceSLO.Target.Availability).RemainingPct
	}

	return resp
}

// ==================== 域名详情 ====================

// DomainDetail GET /api/v2/slo/domains/detail
// Detail 单个入口（按服务键找实时入口 SLO）；没有时给一个状态未知的空入口
func Detail(ctx context.Context, src Source, clusterID, host, timeRange string) (*model.DomainSLO, error) {
	v := view{src: src}

	otel, err := v.src.GetOTelSnapshot(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 OTel 快照: %w", err)
	}

	targetMap, err := v.loadTargetMap(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 SLO 目标: %w", err)
	}

	// 查找匹配的 IngressSLO
	if otel != nil {
		for _, ing := range otel.SLOIngress {
			if ing.ServiceKey == host {
				domain := v.buildDomainFromIngress(ctx, clusterID, ing, timeRange, targetMap)
				return &domain, nil
			}
		}
	}

	// 未找到，返回空数据
	return &model.DomainSLO{
		Host:   host,
		Target: defaultTarget(),
		Status: statusUnknown,
		Trend:  "stable",
	}, nil
}

// ==================== 域名历史 ====================

// DomainHistory GET /api/v2/slo/domains/history
// History 入口的历史（窗口的预聚合历史，没有时退回最近 15 分钟的快照时间线），按时间排好，每点带到这一点为止的剩余预算
func History(ctx context.Context, src Source, clusterID, host, timeRange string) (*model.SLODomainHistoryResponse, error) {
	v := view{src: src}

	// 加载 targets 用于计算 error budget
	targetMap, err := v.loadTargetMap(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 SLO 目标: %w", err)
	}

	availTarget := resolveTarget(targetMap, host).Availability

	// 域名 → ServiceKey 映射（与 LatencyDistribution 一致）
	mappings, err := v.src.GetSLORouteMappingsByDomain(ctx, clusterID, host)
	if err != nil {
		return nil, fmt.Errorf("读路由映射: %w", err)
	}
	snap, err := v.src.GetOTelSnapshot(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 OTel 快照: %w", err)
	}
	var windowed, recent []slomodel.IngressSLO
	if snap != nil {
		recent = snap.SLOIngress
		if snap.SLOWindows != nil {
			if w, ok := snap.SLOWindows[timeRange]; ok && w != nil {
				windowed = w.Current
			}
		}
	}
	serviceKeys := ServiceKeysForDomain(host, IngressForLookup(windowed, recent), mappings)

	// 优先从 SLOWindows[timeRange].History 获取历史数据
	var points []historyPoint

	otel := snap

	windowHit := false
	if otel != nil && otel.SLOWindows != nil {
		if w, ok := otel.SLOWindows[timeRange]; ok && w.History != nil {
			for _, p := range w.History {
				if serviceKeys[p.ServiceKey] {
					points = append(points, historyPoint{at: p.Timestamp, total: float64(p.TotalRequests), avail: p.Availability,
						errorRate: p.ErrorRate, p95: p.P95Ms, p99: p.P99Ms, rps: p.RPS})
					windowHit = true
				}
			}
		}
	}

	// 回退: OTelTimeline ring buffer（≤15min，10s 精度）
	if !windowHit {
		since := time.Now().Add(-15 * time.Minute)
		timeline, tlErr := v.src.GetOTelTimeline(ctx, clusterID, since)
		if tlErr != nil {
			sloLog.Error("获取 OTelTimeline 失败", "err", tlErr)
		}

		for _, entry := range timeline {
			if entry.Snapshot == nil {
				continue
			}
			for _, ing := range entry.Snapshot.SLOIngress {
				if serviceKeys[ing.ServiceKey] {
					points = append(points, historyPoint{at: entry.Timestamp, total: float64(ing.TotalRequests), avail: ing.SuccessRate,
						errorRate: ing.ErrorRate, p95: ing.P95Ms, p99: ing.P99Ms, rps: ing.RPS})
					break
				}
			}
		}
	}

	return &model.SLODomainHistoryResponse{
		Host:    host,
		History: buildHistory(points, availTarget),
	}, nil
}

// ==================== 域名辅助函数 ====================

// ingressToSLOMetrics 将 IngressSLO 转换为 SLOMetrics
// IngressSLO 的 SuccessRate/ErrorRate 已经是 0-100 百分比（ClickHouse 聚合结果）
func ingressToSLOMetrics(ing slomodel.IngressSLO) *model.SLOMetrics {
	p95 := int(ing.P95Ms)
	if p95 == 0 {
		p95 = int(ing.P90Ms) // 回退兼容
	}
	return &model.SLOMetrics{
		Availability:   ing.SuccessRate,
		P95Latency:     p95,
		P99Latency:     int(ing.P99Ms),
		ErrorRate:      ing.ErrorRate,
		RequestsPerSec: ing.RPS,
		TotalRequests:  ing.TotalRequests,
		GoodRequests:   ing.TotalRequests - ing.TotalErrors,
		BadRequests:    ing.TotalErrors,
	}
}

// ServiceLatencyTarget 一个服务的延迟目标：转到它的各个对外域名里最紧的 P95 目标（与 SLO 页同一套取法：没配过的域名用默认）；
// serviceKeys 是路由里这个服务可能写成的后端（namespace/name，见 ClusterSnapshot.BackendKeysOf）；没有域名转到它时 ok = false
func ServiceLatencyTarget(routes []cluster.HostRoute, targets []model.SLOTargetResponse, serviceKeys ...string) (host string, p95Ms float64, ok bool) {
	targetMap := buildTargetMap(targets)
	for _, r := range routes {
		if !slices.ContainsFunc(r.Backends, func(b string) bool { return slices.Contains(serviceKeys, b) }) {
			continue
		}
		t := resolveTarget(targetMap, r.Host)
		if ms := float64(t.P95Latency); !ok || ms < p95Ms {
			host, p95Ms, ok = r.Host, ms, true
		}
	}
	return host, p95Ms, ok
}

// keysByRequests 域名下的后端，按这个窗口的请求数从多到少（一样多按名字）
func keysByRequests[V any](groups map[string]V, ingress map[string]slomodel.IngressSLO) []string {
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := ingress[keys[i]].TotalRequests, ingress[keys[j]].TotalRequests
		if a != b {
			return a > b
		}
		return keys[i] < keys[j]
	})
	return keys
}
