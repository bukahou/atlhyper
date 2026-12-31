package tools

import (
	"context"
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service/query/sloview"
	slomodel "AtlHyper/model_v3/slo"
)

// query_slo 的结果直接取 SLO 页同一个函数（GetSLODomains）：目标、目标窗口的读数、错误预算、达标与否、多久用完
// 都只有页面那一份算法；工具只改写法（延迟写明毫秒），⛔ 不另算

// sloFields 结果里各项的叫法（工具说明由它渲染；测试核对说明里列的每一项都在结果里）
var sloFields = []struct{ key, text string }{
	{"status", "达标与否（healthy 达标 / warning 告警 / critical 没达标 / unknown 判断不了）"},
	{"target", "目标：可用性（%）、P95 延迟（毫秒）、目标窗口（天）"},
	{"inTargetWindow", "目标窗口里的可用性、错误率、P95 与 P99 延迟（毫秒）、每秒请求、好 / 坏请求数"},
	{"budget", "错误预算（页面上叫「还能错多少」）：还剩多少（%，超支为负）、允许出错几次、已经出错几次、按现在的燃烧率多少小时用完（不在烧或已用完时为空）、各档燃烧率"},
	{"backends", "这个入口背后的各个后端在目标窗口里的读数"},
	{"backendCoverage", "各组读数纳入了几个后端（inTargetWindow 目标窗口、burnRates 各档燃烧率、inViewWindow 这段时间）：included 算进了几个、expected 应有几个、" +
		"missing 没算进的后端与原因（zero_traffic 这段时间有样本、没有请求；no_samples 一个样本都没有，没采到）、unattributed 这段时间有请求但归不到任何域名的后端个数；" +
		"basis 为 observed_backends 时那组读数只是已观测的后端的，不能据此说整个入口安全；为 null 时不知道（Station 没带样本情况）"},
}

func sloDescription() string {
	parts := make([]string, 0, len(sloFields))
	for _, f := range sloFields {
		parts = append(parts, f.key+"："+f.text)
	}
	return "查询对外入口（域名）的 SLO，与 SLO 页同一份：" + strings.Join(parts, "；") + "。" +
		"达标与否与错误预算按每个入口自己的目标窗口算（「本周还能错多少」「还剩多少预算」就看它）；结果的 summary 是全部入口的汇总（达标几个、预算最紧的入口、P95 最慢的入口）。" +
		"给了 window 时另带这段时间的读数（inViewWindow），只作走势参考，不改变达标与预算。" +
		"domain 可以写域名，也可以写入口背后的服务（命名空间/服务名、事件主体的写法 命名空间/ingress/名字、只有名字）：按服务对上时给它服务的全部域名，结果的 resolvedFrom 是给的写法；" +
		"只有名字且不止一个命名空间里有时不给读数，ambiguous 为 true、candidates 列出候选（域名与后端），换成其中的域名再查；什么都对不上时查不到（不是请求数为 0）。" +
		"给了 domain 时每个入口另带状态码分布（statusCodes）与 5xx 按后端拆开各占多少（errors5xxByBackend），以及 errorsOverTime（5xx 按时间的分布：每格的 5xx 与 4xx 个数，只列有 4xx / 5xx 的格；" +
		"peaks 是 5xx 最多的几格与各占多少；target.bad 是目标窗口的坏请求数；backends 写明背后各服务有没有链路数据）：" +
		"没给 window 时按这个入口的目标窗口分格（问「预算是哪段时间烧掉的」就看它），给了 window 时按那段时间；" +
		"4xx 是调用方的问题，不算进错误预算。" +
		"window 给 30d、90d 时由主控存着的各小时合出来（一小时变一次，一天一格）：heldSeconds 有值 = 存着的不满这么久，只有这么多秒的数、从 dataFrom 起；" +
		"入口的 partialData 是目标窗口不满，同一个意思。没有数的日子是不知道，⛔ 不说成没有出错"
}

// sloReading 一组读数（延迟写明毫秒）
type sloReading struct {
	Availability float64 `json:"availability"`
	ErrorRate    float64 `json:"errorRate"`
	P95LatencyMs int     `json:"p95LatencyMs"`
	P99LatencyMs int     `json:"p99LatencyMs"`
	// P95Estimated 入口的耗时只分很少几档：分位数只是估的
	P95Estimated   bool    `json:"p95Estimated,omitempty"`
	RequestsPerSec float64 `json:"requestsPerSec"`
	TotalRequests  int64   `json:"totalRequests"`
	GoodRequests   int64   `json:"goodRequests"`
	BadRequests    int64   `json:"badRequests"`
}

func readingOf(m *model.SLOMetrics) *sloReading {
	if m == nil {
		return nil
	}
	return &sloReading{Availability: m.Availability, ErrorRate: m.ErrorRate, P95LatencyMs: m.P95Latency, P99LatencyMs: m.P99Latency, P95Estimated: m.P95Estimated,
		RequestsPerSec: m.RequestsPerSec, TotalRequests: m.TotalRequests, GoodRequests: m.GoodRequests, BadRequests: m.BadRequests}
}

type sloTarget struct {
	Availability float64 `json:"availability"`
	P95LatencyMs int     `json:"p95LatencyMs"`
	WindowDays   int     `json:"windowDays"`
}

type sloBudget struct {
	RemainingPct   *float64 `json:"remainingPct"`
	AllowedEvents  int64    `json:"allowedEvents"`
	ConsumedEvents int64    `json:"consumedEvents"`
	ExhaustHours   *float64 `json:"exhaustHours"`
	BurnRates      any      `json:"burnRates"`
}

type sloBackend struct {
	Service        string      `json:"service"`
	Status         string      `json:"status"`
	InTargetWindow *sloReading `json:"inTargetWindow"`
}

// sloCoverage 各组读数纳入了几个后端（页面同一份）
type sloCoverage struct {
	InTargetWindow *model.SLOBackendCoverage  `json:"inTargetWindow"`
	BurnRates      []model.SLOBackendCoverage `json:"burnRates"`
	InViewWindow   *model.SLOBackendCoverage  `json:"inViewWindow,omitempty"`
}

type sloDomain struct {
	Domain                string `json:"domain"`
	Status                string `json:"status"`
	TargetWindow          string `json:"targetWindow"`
	TargetWindowCollected bool   `json:"targetWindowCollected"`
	// PartialData 数据还不满目标窗口（只有 spanSeconds 这么久）；enough = false 时先不下结论。满了不给
	PartialData     *model.SLOPartialData `json:"partialData,omitempty"`
	Target          *sloTarget            `json:"target"`
	InTargetWindow  *sloReading           `json:"inTargetWindow"`
	Budget          *sloBudget            `json:"budget"`
	Backends        []sloBackend          `json:"backends"`
	BackendCoverage sloCoverage           `json:"backendCoverage"`
	ViewWindow      string                `json:"viewWindow,omitempty"`
	InViewWindow    *sloReading           `json:"inViewWindow,omitempty"`
	// ErrorsOverTime 给了域名时：5xx 按时间的分布（格只列有 4xx / 5xx 的）
	ErrorsOverTime *model.SLODomainErrorsResponse `json:"errorsOverTime,omitempty"`
	// 给了域名时：这个入口在查看窗口里合起来的状态码分布与 5xx 按后端拆开
	StatusCodesWindow  string                      `json:"statusCodesWindow,omitempty"`
	StatusCodes        []model.StatusCodeBreakdown `json:"statusCodes,omitempty"`
	Errors5xxByBackend []model.SLOBackendErrors    `json:"errors5xxByBackend,omitempty"`
}

func querySLO(ctx context.Context, d Deps, clusterID string, p querySLOParams) (string, error) {
	if d.SLOView == nil {
		return "", errNotWired("SLO")
	}
	window := orDefaultString(p.Window, slomodel.DefaultWindow)
	page, err := d.SLOView.GetSLODomains(ctx, clusterID, window, "")
	if err != nil {
		return "", fmt.Errorf("读 SLO 失败: %w", err)
	}
	if page == nil {
		return "", fmt.Errorf("%w：%s", ErrNoClusterData, clusterID)
	}
	picked, err := pickSLODomains(page.Domains, p.Domain)
	if err != nil {
		return "", err
	}
	if picked.ambiguous {
		return marshal(map[string]any{"ambiguous": true, "given": p.Domain, "candidates": picked.candidates,
			"hint": "这个名字在集群里不止一个入口：换成候选里的域名（或 命名空间/名字）再查"})
	}
	domains := make([]sloDomain, 0, len(picked.domains))
	for _, src := range picked.domains {
		dom := sloDomainOf(src, p.Window)
		if p.Domain != "" {
			if dom.ErrorsOverTime, err = domainErrorsOverTime(ctx, d, clusterID, src.Domain, orDefaultString(p.Window, dom.TargetWindow)); err != nil {
				return "", err
			}
			if err := withDomainStatusCodes(ctx, d, clusterID, window, &dom); err != nil {
				return "", err
			}
		}
		domains = append(domains, dom)
		if len(domains) == maxSLOServices {
			break
		}
	}
	out := map[string]any{"summary": page.Summary, "domains": domains, "count": len(domains)}
	if page.HeldSeconds != nil {
		out["heldSeconds"], out["dataFrom"] = page.HeldSeconds, page.DataFrom
	}
	if picked.resolvedFrom != "" {
		out["resolvedFrom"] = picked.resolvedFrom
	}
	return marshal(out)
}

// domainErrorsOverTime 一个入口的 5xx 按时间的分布（页面同一个函数）；目标窗口没有对应的一档时按默认窗口。格只留有 4xx / 5xx 的，结果短一些
func domainErrorsOverTime(ctx context.Context, d Deps, clusterID, host, window string) (*model.SLODomainErrorsResponse, error) {
	if slomodel.CheckViewWindow(window) != nil {
		window = slomodel.DefaultWindow
	}
	got, err := d.SLOView.GetSLODomainErrors(ctx, clusterID, host, window)
	if err != nil {
		return nil, fmt.Errorf("读 %s 的 5xx 分布失败: %w", host, err)
	}
	if got == nil {
		return nil, nil
	}
	out := *got
	out.Buckets = make([]model.SLOErrorBucket, 0, len(got.Buckets))
	for _, b := range got.Buckets {
		if b.Errors5xx > 0 || b.Errors4xx > 0 {
			out.Buckets = append(out.Buckets, b)
		}
	}
	return &out, nil
}

func sloDomainOf(src *model.DomainSLOResponseV2, viewWindow string) sloDomain {
	out := sloDomain{Domain: src.Domain, Status: src.Status, TargetWindowCollected: src.TargetWindowCollected, PartialData: src.PartialData,
		InTargetWindow: readingOf(src.TargetSummary), Backends: []sloBackend{},
		BackendCoverage: sloCoverage{InTargetWindow: src.TargetCoverage, BurnRates: src.BurnCoverage}}
	if out.BackendCoverage.BurnRates == nil {
		out.BackendCoverage.BurnRates = []model.SLOBackendCoverage{}
	}
	if t := src.Target; t != nil {
		out.Target = &sloTarget{Availability: t.Availability, P95LatencyMs: t.P95Latency, WindowDays: t.WindowDays}
		out.TargetWindow, _ = slomodel.TargetWindow(t.WindowDays)
	}
	if b := src.Budget; b != nil {
		out.Budget = &sloBudget{RemainingPct: src.ErrorBudgetRemaining, AllowedEvents: b.AllowedEvents, ConsumedEvents: b.ConsumedEvents,
			ExhaustHours: b.ExhaustHours, BurnRates: b.BurnRates}
	} else if src.ErrorBudgetRemaining != nil {
		out.Budget = &sloBudget{RemainingPct: src.ErrorBudgetRemaining}
	}
	for _, s := range src.Services {
		name := s.ServiceKey
		if s.Namespace != "" && s.ServiceName != "" {
			name = s.Namespace + "/" + s.ServiceName
		}
		out.Backends = append(out.Backends, sloBackend{Service: name, Status: s.Status, InTargetWindow: readingOf(s.TargetSummary)})
	}
	if viewWindow != "" {
		out.ViewWindow, out.InViewWindow = viewWindow, readingOf(src.Summary)
		out.BackendCoverage.InViewWindow = src.Coverage
	}
	return out
}

// withDomainStatusCodes 一个入口（按对上的域名）合起来的状态码分布与 5xx 按后端拆开（SLO 页入口详情同一个合并函数）
func withDomainStatusCodes(ctx context.Context, d Deps, clusterID, window string, dom *sloDomain) error {
	if slomodel.IsLongWindow(window) { // 不在快照里
		dist, err := d.SLOView.GetSLODomainLatency(ctx, clusterID, dom.Domain, window)
		if err != nil {
			return fmt.Errorf("读 %s 的状态码分布失败: %w", dom.Domain, err)
		}
		dom.StatusCodesWindow, dom.StatusCodes, dom.Errors5xxByBackend = window, dist.StatusCodes, dist.Backends
		return nil
	}
	if d.Snapshots == nil {
		return nil
	}
	snapshot, err := d.Snapshots.GetSnapshot(clusterID)
	if err != nil {
		return fmt.Errorf("读取快照失败: %w", err)
	}
	if snapshot == nil || snapshot.OTel == nil {
		return nil
	}
	otel := snapshot.OTel
	source, windowed := otel.SLOIngress, []slomodel.IngressSLO(nil)
	if w, ok := otel.SLOWindows[window]; ok && w != nil {
		source, windowed = w.Current, w.Current
	}
	var mappings []*model.SLORouteMapping
	if d.SLORoutes != nil {
		if mappings, err = d.SLORoutes.GetSLORouteMappingsByDomain(ctx, clusterID, dom.Domain); err != nil {
			return fmt.Errorf("读取路由映射失败: %w", err)
		}
	}
	keys := sloview.ServiceKeysForDomain(dom.Domain, sloview.IngressForLookup(windowed, otel.SLOIngress), mappings)
	dist := sloview.LatencyDistribution(dom.Domain, source, keys, nil)
	dom.StatusCodesWindow, dom.StatusCodes, dom.Errors5xxByBackend = window, dist.StatusCodes, dist.Backends
	return nil
}
