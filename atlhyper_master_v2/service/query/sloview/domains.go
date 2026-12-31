// Package sloview SLO 入口页的组装（查询层，只读）：入口列表、单个入口、入口的历史。
// 数据来自快照里的入口 SLO（按窗口预聚合）、路由映射与 SLO 目标；网关只管参数与响应。
package sloview

import (
	"context"
	"slices"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/slo"
	"AtlHyper/common/logger"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// Source 组装用到的数据（*query.QueryService 满足）
type Source interface {
	GetOTelSnapshot(ctx context.Context, clusterID string) (*cluster.OTelSnapshot, error)
	GetOTelTimeline(ctx context.Context, clusterID string, since time.Time) ([]cluster.OTelEntry, error)
	GetSLOAllDomains(ctx context.Context, clusterID string) ([]string, error)
	GetSLORouteMappingByServiceKey(ctx context.Context, clusterID, serviceKey string) (*model.SLORouteMapping, error)
	GetSLORouteMappingsByDomain(ctx context.Context, clusterID, domain string) ([]*model.SLORouteMapping, error)
	GetSLOTargets(ctx context.Context, clusterID string) ([]model.SLOTargetResponse, error)
	// GetSLOEntryHistory 主控存着的各小时合出来的 30 天、90 天（只在用得到时读）
	GetSLOEntryHistory(ctx context.Context, clusterID string) (*slo.EntryHistory, error)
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

// ──────────────────────────────────────────────────────────────
// SLO 目标
// ──────────────────────────────────────────────────────────────

// loadTargetMap 读取集群的 SLO 目标；读失败要报错，⛔ 不能悄悄按默认目标判定
func (v view) loadTargetMap(ctx context.Context, clusterID string) (map[string]model.SLOTargetResponse, error) {
	targets, err := v.src.GetSLOTargets(ctx, clusterID)
	if err != nil {
		sloLog.Warn("读取 SLO 目标失败", "cluster", clusterID, "err", err)
		return nil, err
	}
	return buildTargetMap(targets), nil
}

// defaultTarget 未配置目标时的兜底。
// 99% / 300ms / 7 天窗口 —— 7 天对齐 ClickHouse 的 TTL，刚装好也很快就满；更长的要自己选。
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

// ==================== 域名列表 ====================

// Domains GET /api/v2/slo/domains/v2 的入口列表：达标与否、错误预算、和目标比的读数按各入口的目标窗口（见 assess，与汇总同一份）；
// 查看窗口 timeRange（slomodel.ViewWindows 里的一档，网关已校验）只决定「这段时间」的读数（Summary / Previous / 各后端的 Current）。状态条固定是最近 24 小时与 7 天
func Domains(ctx context.Context, src Source, clusterID, timeRange string, envs Environments) (*model.SLODomainsResponseV2, error) {
	a, err := assess(ctx, src, clusterID, timeRange)
	if err != nil {
		return nil, err
	}
	return a.response(timeRange, envs), nil
}

// response 按环境筛、填上查看窗口的读数与状态条、排好
func (a *assessment) response(timeRange string, envs Environments) *model.SLODomainsResponseV2 {
	envs.apply(a)
	current, previous := viewIngress(a.otel, timeRange)
	for i := range a.domains {
		d, own := &a.domains[i], a.otel
		if a.long != nil {
			own = a.snapshotOf(d)
			current, previous = viewIngress(own, timeRange)
		}
		withViewReadings(d, current, previous)
		withViewCoverage(d, own, timeRange, a.attributed)
	}
	withBars(a.domains, a.otel, time.Now())
	sortDomains(a.domains)
	resp := &model.SLODomainsResponseV2{Window: timeRange, WindowOptions: model.SLOWindowOptions, Domains: a.domains, Summary: a.summary}
	a.long.withHeld(resp, timeRange)
	return resp
}

// viewIngress 查看窗口的入口数据（按后端）：7 天以内的这一档没有数据时退回最近 5 分钟（SLOIngress）
func viewIngress(otel *cluster.OTelSnapshot, timeRange string) (current, previous map[string]slomodel.IngressSLO) {
	var cur, prev []slomodel.IngressSLO
	if otel != nil && otel.SLOWindows != nil {
		if w, ok := otel.SLOWindows[timeRange]; ok && w != nil {
			cur, prev = w.Current, w.Previous
		}
	}
	if len(cur) == 0 && otel != nil && !slomodel.IsLongWindow(timeRange) {
		cur = otel.SLOIngress
	}
	current = make(map[string]slomodel.IngressSLO, len(cur))
	for _, ing := range cur {
		current[ing.ServiceKey] = ing
	}
	previous = make(map[string]slomodel.IngressSLO, len(prev))
	for _, ing := range prev {
		previous[ing.ServiceKey] = ing
	}
	return current, previous
}

// withViewReadings 填上查看窗口（这段时间）的读数：各后端的 Current / Previous 与入口合起来的 Summary / Previous；没有请求的为 null
func withViewReadings(d *model.DomainSLOResponseV2, current, previous map[string]slomodel.IngressSLO) {
	var cur, prev []slomodel.IngressSLO
	for i := range d.Services {
		s := &d.Services[i]
		if ing, ok := current[s.ServiceKey]; ok && ing.TotalRequests > 0 {
			s.Current = ingressToSLOMetrics(ing)
			cur = append(cur, ing)
		}
		if ing, ok := previous[s.ServiceKey]; ok && ing.TotalRequests > 0 {
			s.Previous = ingressToSLOMetrics(ing)
			prev = append(prev, ing)
		}
	}
	d.Summary = mergeIngress(cur)
	d.Previous = mergeIngress(prev)
}

// fallbackDomainName 路由映射表为空时的域名来源。
//
// Agent 侧的 RouteRepository 已经从 HTTPRoute 解析出真实域名填进 DisplayName，
// 这里直接用即可；只有它缺失（或未解析、等于 ServiceKey）时才退回 ServiceKey。
// 否则页面会显示 "shop/gateway" 而不是 "shop-api.example.com"。
func fallbackDomainName(ing slomodel.IngressSLO) string {
	if ing.DisplayName != "" && ing.DisplayName != ing.ServiceKey {
		return ing.DisplayName
	}
	return ing.ServiceKey
}

// ==================== 域名辅助函数 ====================

// ServiceLatencyTarget 一个服务的延迟目标：转到它的各个对外域名里最紧的 P95 目标（与 SLO 页同一套取法：没配过的域名用默认）；
// serviceKeys 是路由里这个服务可能写成的后端（namespace/name，见 serviceresolve.Resolver.BackendKeysOf）；没有域名转到它时 ok = false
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
