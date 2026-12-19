package sloview

import (
	"context"
	"fmt"
	"slices"
	"sort"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/slo"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// 达标与否、错误预算、多久用完只按目标自己的窗口（target.windowDays，对应 Agent 预先算好的同样长的一档）算，
// 与顶栏的查看窗口无关。SLO 页表里和目标比的数、页顶的四个数、总览的「N 个入口里 N 个达标」都取这里的同一份。
// 目标窗口这一轮没采到时不拿别的窗口顶替：达标与否、预算都是未知。

// assessment 一次评估：快照、各入口按目标窗口的结果（查看窗口的读数由 Domains 另外填）与汇总
type assessment struct {
	otel    *cluster.OTelSnapshot
	domains []model.DomainSLOResponseV2
	summary model.SLOSummary
	// attributed 全部入口背后的后端（后端纳入情况里「归不到域名」按它数）
	attributed map[string]bool
}

// Summary 各入口按自己的目标窗口达标与否的汇总（与 SLO 页顶上的四个数同一份、同一个口径）
func Summary(ctx context.Context, src Source, clusterID string) (*model.SLOSummary, error) {
	a, err := assess(ctx, src, clusterID)
	if err != nil {
		return nil, err
	}
	return &a.summary, nil
}

func assess(ctx context.Context, src Source, clusterID string) (*assessment, error) {
	v := view{src: src}
	otel, err := src.GetOTelSnapshot(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 OTel 快照: %w", err)
	}
	domainNames, err := src.GetSLOAllDomains(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读域名列表: %w", err)
	}
	targetMap, err := v.loadTargetMap(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 SLO 目标: %w", err)
	}

	windows := newTargetWindows(otel)
	domains := []model.DomainSLOResponseV2{}
	if len(domainNames) == 0 {
		// 路由映射为空：一个后端一个入口，域名取 Agent 解析出的显示名
		for _, ing := range fallbackEntries(otel) {
			host := fallbackDomainName(ing)
			// 目标按页面上的域名存（改目标时传的是它），⛔ 不按服务键找
			services := []model.ServiceSLO{{ServiceKey: ing.ServiceKey, ServiceName: ing.DisplayName}}
			domains = append(domains, assessDomain(host, true, services, resolveTarget(targetMap, host), otel, windows))
		}
	} else {
		for _, name := range domainNames {
			domains = append(domains, v.assessMappedDomain(ctx, clusterID, name, targetMap, otel, windows))
		}
	}
	attributed := attributedKeys(domains)
	withTargetCoverage(domains, otel, attributed)
	return &assessment{otel: otel, domains: domains, summary: summarize(domains, otel), attributed: attributed}, nil
}

// assessMappedDomain 有路由映射的域名：后端按映射分组（每个后端一行，路径并在一起）
func (v view) assessMappedDomain(ctx context.Context, clusterID, domain string, targetMap map[string]model.SLOTargetResponse, otel *cluster.OTelSnapshot, windows *targetWindows) model.DomainSLOResponseV2 {
	target := resolveTarget(targetMap, domain)
	mappings, err := v.src.GetSLORouteMappingsByDomain(ctx, clusterID, domain)
	if err != nil {
		sloLog.Error("获取路由映射失败", "domain", domain, "err", err)
		return model.DomainSLOResponseV2{Domain: domain, TLS: true, Target: target, Status: statusUnknown}
	}
	groups := make(map[string][]*model.SLORouteMapping)
	for _, m := range mappings {
		groups[m.ServiceKey] = append(groups[m.ServiceKey], m)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	services := make([]model.ServiceSLO, 0, len(keys))
	for _, key := range keys {
		first := groups[key][0]
		var paths []string
		for _, m := range groups[key] {
			paths = append(paths, m.PathPrefix)
		}
		services = append(services, model.ServiceSLO{
			ServiceKey: key, ServiceName: first.ServiceName, ServicePort: first.ServicePort,
			Namespace: first.Namespace, Paths: paths, IngressName: first.IngressName,
		})
	}
	tls := true
	if len(mappings) > 0 {
		tls = mappings[0].TLS
	}
	return assessDomain(domain, tls, services, target, otel, windows)
}

// assessDomain 一个入口按目标窗口判：每个后端的读数、状态、预算，入口合起来的读数、预算，入口的状态取后端里最差的
func assessDomain(host string, tls bool, services []model.ServiceSLO, target *model.SLOTargetSpec, otel *cluster.OTelSnapshot, windows *targetWindows) model.DomainSLOResponseV2 {
	d := model.DomainSLOResponseV2{Domain: host, TLS: tls, Services: services, Target: target, Status: statusUnknown}
	win, collected := windows.lookup(target.WindowDays)
	d.TargetWindowCollected = collected
	var items []slomodel.IngressSLO
	for i := range d.Services {
		s := &d.Services[i]
		s.Target, s.Status = target, statusUnknown
		ing, ok := win[s.ServiceKey]
		if !ok || ing.TotalRequests == 0 {
			continue
		}
		items = append(items, ing)
		s.TargetSummary = ingressToSLOMetrics(ing)
		s.Status = slo.DetermineStatus(s.TargetSummary.TotalRequests, s.TargetSummary.BadRequests, target.Availability, s.TargetSummary.P95Latency, target.P95Latency)
		s.ErrorBudget = budgetLeft(s.TargetSummary, target)
		s.Budget = buildBudget(otel, []string{s.ServiceKey}, s.TargetSummary, target)
		d.Status = worseStatus(d.Status, s.Status)
	}
	if merged := mergeIngress(items); merged != nil {
		d.TargetSummary = merged
		d.ErrorBudgetRemaining = budgetLeft(merged, target)
		keys := make([]string, 0, len(d.Services))
		for _, s := range d.Services {
			keys = append(keys, s.ServiceKey)
		}
		d.Budget = buildBudget(otel, keys, merged, target)
	}
	return d
}

// budgetLeft 目标窗口里剩余的错误预算（百分比）
func budgetLeft(cur *model.SLOMetrics, target *model.SLOTargetSpec) *float64 {
	left := slo.CalculateErrorBudget(cur.TotalRequests, cur.BadRequests, target.Availability).RemainingPct
	return &left
}

// statusRank 状态的轻重（入口取后端里最重的）
var statusRank = map[string]int{statusUnknown: 0, statusHealthy: 1, statusWarning: 2, statusCritical: 3}

func worseStatus(a, b string) string {
	if statusRank[b] > statusRank[a] {
		return b
	}
	return a
}

// buildBudget 组装错误预算（按目标窗口的读数 cur）与多窗口燃烧率；keys 是合起来算的后端（入口传它背后的全部后端，单个后端传自己）。
//
// 每个窗口的错误率取自 Agent 预聚合的同名窗口 —— Master 不连 ClickHouse，
// 窗口数据必须由 Agent 提供。缺某个窗口时那一档不出现，而不是填 0
// （填 0 会让"没数据"看起来像"很健康"）。
// 多久用完：剩余按目标窗口，燃烧率取不长于目标窗口的最长一档（短窗口的尖刺不代表趋势）；那一档没采到时不给
func buildBudget(otel *cluster.OTelSnapshot, keys []string, cur *model.SLOMetrics, target *model.SLOTargetSpec) *model.SLOBudget {
	if cur == nil || target == nil {
		return nil
	}
	budget := slo.CalculateErrorBudget(cur.TotalRequests, cur.BadRequests, target.Availability)
	out := &model.SLOBudget{
		RemainingPct:   budget.RemainingPct,
		AllowedEvents:  budget.AllowedEvents,
		ConsumedEvents: budget.ConsumedEvents,
	}
	etaWindow, etaOK := slo.ExhaustWindow(target.WindowDays)
	if otel != nil && otel.SLOWindows != nil {
		for _, w := range slo.BurnRateWindows {
			total, bad, ok := windowCounts(otel.SLOWindows[w], keys)
			if !ok {
				continue
			}
			rate := slo.BuildBurnRateWindow(w, total, bad, target.Availability)
			out.BurnRates = append(out.BurnRates, rate)
			if etaOK && w == etaWindow {
				if hours, ok := slo.EstimateExhaustHours(out.RemainingPct, rate.Rate, target.WindowDays); ok {
					out.ExhaustHours = &hours
				}
			}
		}
	}
	return out
}

// windowCounts 一档窗口里这几个后端合起来的请求数与坏请求数（燃烧率按次数精确算，见 slo.BuildBurnRateWindow）。
// 按次数合并，几个后端流量差得再多也不会被请求最多的那个盖住；这几个后端这一档都没出现（或这一档没采到）时 ok = false
func windowCounts(win *slomodel.SLOWindowData, keys []string) (total, bad int64, ok bool) {
	if win == nil {
		return 0, 0, false
	}
	for _, ing := range win.Current {
		if !slices.Contains(keys, ing.ServiceKey) {
			continue
		}
		total += ing.TotalRequests
		bad += ing.TotalErrors
		ok = true
	}
	return total, bad, ok
}

// targetWindows 快照里各档窗口按后端分好的入口数据（目标窗口一样的入口共用）
type targetWindows struct {
	otel  *cluster.OTelSnapshot
	byKey map[string]map[string]slomodel.IngressSLO
}

func newTargetWindows(otel *cluster.OTelSnapshot) *targetWindows {
	return &targetWindows{otel: otel, byKey: map[string]map[string]slomodel.IngressSLO{}}
}

// lookup 目标窗口（天）那一档的入口数据；没有同样长的一档、或这一轮快照里没有时 collected = false
func (w *targetWindows) lookup(days int) (ingress map[string]slomodel.IngressSLO, collected bool) {
	key, ok := slomodel.TargetWindow(days)
	if !ok || w.otel == nil || w.otel.SLOWindows == nil || w.otel.SLOWindows[key] == nil {
		return nil, false
	}
	if m, ok := w.byKey[key]; ok {
		return m, true
	}
	m := make(map[string]slomodel.IngressSLO)
	for _, ing := range w.otel.SLOWindows[key].Current {
		m[ing.ServiceKey] = ing
	}
	w.byKey[key] = m
	return m, true
}

// fallbackEntries 路由映射为空时的入口：快照里出现过的后端（各档窗口与最近 5 分钟的并起来，入口列表不随查看窗口变），按域名排
func fallbackEntries(otel *cluster.OTelSnapshot) []slomodel.IngressSLO {
	if otel == nil {
		return nil
	}
	seen := map[string]int{}
	var out []slomodel.IngressSLO
	add := func(items []slomodel.IngressSLO) {
		for _, ing := range items {
			i, ok := seen[ing.ServiceKey]
			if !ok {
				seen[ing.ServiceKey] = len(out)
				out = append(out, slomodel.IngressSLO{ServiceKey: ing.ServiceKey, DisplayName: ing.DisplayName})
				continue
			}
			if fallbackDomainName(out[i]) == out[i].ServiceKey {
				out[i].DisplayName = ing.DisplayName // 先看到的那一档没解析出域名时用后面的
			}
		}
	}
	for _, w := range slomodel.Windows {
		if data := otel.SLOWindows[w]; data != nil {
			add(data.Current)
		}
	}
	add(otel.SLOIngress)
	sort.SliceStable(out, func(i, j int) bool { return fallbackDomainName(out[i]) < fallbackDomainName(out[j]) })
	return out
}

// summarize 汇总：判得出的入口（目标窗口里有请求）才进平均、预算最紧、最慢；没有请求、没采到的分开数
func summarize(domains []model.DomainSLOResponseV2, otel *cluster.OTelSnapshot) model.SLOSummary {
	sum := model.SLOSummary{Total: len(domains), TotalDomains: len(domains)}
	if otel != nil {
		sum.TotalServices = len(otel.SLOIngress)
	}
	var availSum, budgetSum float64
	days := 0
	for i, d := range domains {
		if d.Target != nil {
			if i == 0 {
				days = d.Target.WindowDays
			} else if days != d.Target.WindowDays {
				days = -1
			}
		}
		switch d.Status {
		case statusHealthy:
			sum.HealthyCount++
			sum.Passing++
		case statusWarning:
			sum.WarningCount++
		case statusCritical:
			sum.CriticalCount++
		}
		switch {
		case !d.TargetWindowCollected:
			sum.NotCollected++
			continue
		case d.TargetSummary == nil || d.ErrorBudgetRemaining == nil:
			sum.NoData++
			continue
		}
		sum.Judged++
		availSum += d.TargetSummary.Availability
		budgetSum += *d.ErrorBudgetRemaining
		sum.TotalRPS += d.TargetSummary.RequestsPerSec
		if sum.TightestBudget == nil || *d.ErrorBudgetRemaining < sum.TightestBudget.Value {
			sum.TightestBudget = &model.SLOHostValue{Host: d.Domain, Value: *d.ErrorBudgetRemaining}
		}
		if p95 := float64(d.TargetSummary.P95Latency); sum.Slowest == nil || p95 > sum.Slowest.Value {
			sum.Slowest = &model.SLOHostValue{Host: d.Domain, Value: p95}
		}
	}
	if days > 0 {
		sum.WindowDays = days
	}
	if sum.Judged > 0 {
		a, b := availSum/float64(sum.Judged), budgetSum/float64(sum.Judged)
		sum.AvgAvailability, sum.AvgErrorBudget = &a, &b
	}
	return sum
}
