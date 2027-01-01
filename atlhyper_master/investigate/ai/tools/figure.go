package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/services/tracesteps"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
	slomodel "AtlHyper/model_v3/slo"
)

// FigureToolName 在回答里放图的工具
const FigureToolName = "show_figure"

// ChainReader 事件的故障链（service.Query 满足）
type ChainReader interface {
	GetIncidentChain(ctx context.Context, incidentID string, now time.Time) (*model.IncidentChain, error)
}

type figureParams struct {
	Kind       string `json:"kind" jsonschema:"chain = 一起事件的故障链；series = 一个对象最近 1 小时的一条曲线；trace = 一条链路的瀑布图"`
	TraceID    string `json:"trace_id,omitempty" jsonschema:"kind = trace 时必填：链路的 traceId"`
	IncidentID string `json:"incident_id,omitempty" jsonschema:"kind = chain 时必填：事件编号"`
	Metric     string `json:"metric,omitempty" jsonschema:"kind = series 时必填：node.memory / node.cpu（节点）、service.p95（服务）、pod.memory（Pod）或 slo.error_rate（入口）"`
	EntityKey  string `json:"entity_key,omitempty" jsonschema:"kind = series 时必填：实体键 namespace/type/name（节点是 _cluster/node/<名字> 或 /node/<名字>；Pod 是 <命名空间>/pod/<名字>；入口是 <命名空间>/ingress/<后端服务名>，也可以直接给域名）"`
}

// figureCases 每种图看的权限与数据档：权限与网关上读同一份数据的接口一致
var figureCases = []toolkit.AccessCase{
	{When: map[string]string{"kind": model.FigureKindChain}, Access: toolkit.Access{Permission: toolkit.PermAIOpsRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"kind": model.FigureKindTrace}, Access: toolkit.Access{Permission: toolkit.PermTracesRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelTraces},
	{When: map[string]string{"kind": model.FigureKindSeries, "metric": "node.memory"}, Access: toolkit.Access{Permission: PermMetricsRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"kind": model.FigureKindSeries, "metric": "node.cpu"}, Access: toolkit.Access{Permission: PermMetricsRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"kind": model.FigureKindSeries, "metric": "service.p95"}, Access: toolkit.Access{Permission: PermAPMSummaryRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"kind": model.FigureKindSeries, "metric": "pod.memory"}, Access: toolkit.Access{Permission: PermMetricsRead, Sensitivity: toolkit.S0Shape}},
	{When: map[string]string{"kind": model.FigureKindSeries, "metric": "slo.error_rate"}, Access: toolkit.Access{Permission: toolkit.PermSLORead, Sensitivity: toolkit.S0Shape}},
	// metric 没给时也要有权限（处理函数随后会退回参数）
	{When: map[string]string{"kind": model.FigureKindSeries}, Access: toolkit.Access{Permission: toolkit.PermAIOpsRead, Sensitivity: toolkit.S0Shape}},
}

// figureMetricNames 曲线交回给模型时的叫法：能直接写进回答正文（metric 是参数的内部写法，正文里不写）
var figureMetricNames = map[string]string{
	"node.memory":    "内存使用率",
	"node.cpu":       "CPU 使用率",
	"service.p95":    "P95 延迟",
	"pod.memory":     "内存",
	"slo.error_rate": "错误率",
}

// figureWindow 曲线画多长（与快照里每分钟一点的预聚合同样长）
const figureWindow = time.Hour

// 图与网关共用的权限名（toolkit 里没有的两个）
const (
	PermMetricsRead    = "metrics.read"
	PermAPMSummaryRead = "apm.summary.read"
)

func figureTool(chains ChainReader, snaps SnapshotReader, d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[figureParams]{
		Name: FigureToolName,
		Refs: func(p figureParams) []toolkit.Ref {
			if p.Kind == model.FigureKindChain {
				return incidentRef(p.IncidentID)
			}
			if _, typ, name := aiops.SplitEntityKey(p.EntityKey); typ == "" && p.Metric == "slo.error_rate" && name != "" {
				return []toolkit.Ref{{Kind: toolkit.RefIngress, Name: name}} // 直接给了域名
			}
			return entityKeyRef(p.EntityKey)
		},
		Description: "在回答里放一张图给用户看（故障链、最近 1 小时的一条曲线或一条链路的瀑布图），数据由系统取好直接显示，你只会收到一句确认。" +
			"需要让用户看到「怎么传过来的」「什么时候开始变的」「慢在哪一段」时用，每个回答最多放两三张。",
		Mentions:   []toolkit.Mention{{Tools: []string{"query_traces"}, Text: "trace 的 traceId 从 %s 的结果里取。"}},
		Permission: toolkit.PermAIOpsRead,
		Cases:      figureCases,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["kind"].Enum = []any{model.FigureKindChain, model.FigureKindSeries, model.FigureKindTrace}
			s.Properties["metric"].Enum = []any{"node.memory", "node.cpu", "service.p95", "pod.memory", "slo.error_rate"}
		},
		Handler: func(ctx context.Context, clusterID string, p figureParams) (string, error) {
			switch p.Kind {
			case model.FigureKindChain:
				if p.IncidentID == "" {
					return "", fmt.Errorf("%w：kind = chain 要给 incident_id", toolkit.ErrInvalidParams)
				}
				c, err := chains.GetIncidentChain(ctx, p.IncidentID, time.Now())
				if err != nil {
					return "", err
				}
				if !peersAllowed(ctx) {
					c = c.WithoutPeers()
				}
				return toolkit.WithFigure(fmt.Sprintf("已在回答里放了事件 %s 的故障链（%d 环）", p.IncidentID, len(c.Lanes)), model.Figure{Kind: model.FigureKindChain, Chain: c})
			case model.FigureKindSeries:
				s, err := figureSeries(ctx, snaps, d.Pods, clusterID, p.Metric, p.EntityKey, time.Now())
				if err != nil {
					return "", err
				}
				return toolkit.WithFigure(fmt.Sprintf("已在回答里放了 %s 最近 1 小时的%s曲线（%d 个点）", s.Entity.Name, figureMetricNames[p.Metric], len(s.Points)), model.Figure{Kind: model.FigureKindSeries, Series: s})
			case model.FigureKindTrace:
				if p.TraceID == "" {
					return "", fmt.Errorf("%w：kind = trace 要给 trace_id", toolkit.ErrInvalidParams)
				}
				if d.Commands == nil {
					return "", fmt.Errorf("链路查询没有接上")
				}
				detail, err := traceDetail(ctx, d, clusterID, p.TraceID)
				if err != nil {
					return "", err
				}
				flow := tracesteps.Of(detail)
				return toolkit.WithFigure(fmt.Sprintf("已在回答里放了链路 %s 的瀑布图（%d 段，共 %.0f 毫秒）", p.TraceID, detail.SpanCount, detail.DurationMs), model.Figure{Kind: model.FigureKindTrace, Trace: detail, Flow: &flow})
			}
			return "", fmt.Errorf("%w：kind 只能是 chain、series 或 trace", toolkit.ErrInvalidParams)
		},
	})
}

// figureSeries 最近 1 小时、每分钟一点的一条曲线：节点、服务、入口取快照里的预聚合，Pod 内存经 Agent 取 kubelet 统计
func figureSeries(ctx context.Context, snaps SnapshotReader, pods PodSeriesReader, clusterID, metric, entityKey string, now time.Time) (*model.FigureSeries, error) {
	if metric == "" || entityKey == "" {
		return nil, fmt.Errorf("%w：kind = series 要给 metric 与 entity_key", toolkit.ErrInvalidParams)
	}
	if _, ok := figureMetricNames[metric]; !ok {
		return nil, fmt.Errorf("%w：不认识的 metric %q", toolkit.ErrInvalidParams, metric)
	}
	ns, typ, name := aiops.SplitEntityKey(entityKey)
	out := &model.FigureSeries{Metric: metric, Entity: model.ChainEntity{Key: entityKey, Kind: typ, Namespace: ns, Name: name, Present: true}, Points: []model.FigurePoint{}}
	at := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	if metric == "pod.memory" {
		if pods == nil {
			return nil, fmt.Errorf("Pod 的资源曲线没有接上")
		}
		end := now.UTC().Truncate(time.Minute)
		v, err := pods.PodSeries(ctx, clusterID, ns, name, metrics.PodMetricMemory, podmetrics.Window{From: end.Add(-figureWindow), To: end, Step: time.Minute})
		if err != nil {
			return nil, err
		}
		out.Unit = model.PodUnitBytes
		if v != nil {
			for _, p := range v.Points {
				out.Points = append(out.Points, model.FigurePoint{At: p.At, Value: p.Max})
			}
		}
		if len(out.Points) == 0 {
			return nil, fmt.Errorf("最近 1 小时没有 %s 的内存数据（没采到 kubelet 统计）", name)
		}
		return out, nil
	}
	snap, err := snaps.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	if snap == nil || snap.OTel == nil {
		return nil, fmt.Errorf("集群 %s 还没有指标数据", clusterID)
	}
	switch metric {
	case "node.memory", "node.cpu":
		out.Unit = "percent"
		for _, s := range snap.OTel.NodeMetricsSeries {
			if s.NodeName != name {
				continue
			}
			for _, pt := range s.Points {
				v := pt.MemPct
				if metric == "node.cpu" {
					v = pt.CPUPct
				}
				out.Points = append(out.Points, model.FigurePoint{At: at(pt.Timestamp), Value: v})
			}
		}
	case "service.p95":
		out.Unit = "ms"
		for _, s := range snap.OTel.APMTimeSeries {
			if s.ServiceName != name || (ns != "" && s.Namespace != ns) {
				continue
			}
			for _, pt := range s.Points {
				out.Points = append(out.Points, model.FigurePoint{At: at(pt.Timestamp), Value: pt.P95Ms})
			}
		}
	case "slo.error_rate":
		out.Unit = "percent"
		backends := map[string]bool{}
		if typ == "ingress" {
			backends[slomodel.ServiceKey(ns, name)] = true
		} else { // 直接给了域名：这个域名背后的各后端，同一分钟按请求量加权
			out.Entity = model.ChainEntity{Key: entityKey, Kind: "ingress", Name: entityKey, Host: entityKey, Present: true}
			for _, ts := range snap.OTel.SLOTimeSeries {
				if slices.Contains(snap.HostsOf(ts.ServiceName), entityKey) {
					backends[ts.ServiceName] = true
				}
			}
		}
		out.Points = weightedErrorRate(snap.OTel.SLOTimeSeries, backends)
	}
	if len(out.Points) == 0 {
		return nil, fmt.Errorf("最近 1 小时没有 %s 的%s数据", out.Entity.Name, figureMetricNames[metric])
	}
	return out, nil
}

// weightedErrorRate 几个后端每分钟的错误率按请求量加权成一条（一个后端时就是它自己）
func weightedErrorRate(series []cluster.SLOServiceTimeSeries, backends map[string]bool) []model.FigurePoint {
	type acc struct{ errs, rps float64 }
	byMinute := map[time.Time]*acc{}
	for _, ts := range series {
		if !backends[ts.ServiceName] {
			continue
		}
		for _, p := range ts.Points {
			a := byMinute[p.Timestamp]
			if a == nil {
				a = &acc{}
				byMinute[p.Timestamp] = a
			}
			a.errs += p.ErrorRate * p.RPS
			a.rps += p.RPS
		}
	}
	times := make([]time.Time, 0, len(byMinute))
	for t := range byMinute {
		times = append(times, t)
	}
	slices.SortFunc(times, func(a, b time.Time) int { return a.Compare(b) })
	out := make([]model.FigurePoint, 0, len(times))
	for _, t := range times {
		v := 0.0
		if a := byMinute[t]; a.rps > 0 {
			v = a.errs / a.rps
		}
		out = append(out, model.FigurePoint{At: t.UTC().Format(time.RFC3339), Value: v})
	}
	return out
}

// traceDetail 经 Agent 取一条链路（已按瀑布图排好）
func traceDetail(ctx context.Context, d Deps, clusterID, traceID string) (*apm.TraceDetail, error) {
	params := command.QueryTraceDetailParams{TraceID: traceID}
	if err := params.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", toolkit.ErrInvalidParams, err)
	}
	out, err := runCommand(ctx, d, &model.CreateCommandRequest{
		ClusterID: clusterID, Action: command.ActionQueryTraceDetail, Source: command.SourceAI, Params: params.ToParams(),
	})
	if err != nil {
		return nil, err
	}
	var detail apm.TraceDetail
	if err := json.Unmarshal([]byte(out), &detail); err != nil {
		return nil, fmt.Errorf("解析链路 %s: %w", traceID, err)
	}
	if len(detail.Spans) == 0 {
		return nil, fmt.Errorf("%w：没有找到链路 %s", toolkit.ErrNotFound, traceID)
	}
	detail.DropGenAIEventContent() // 图会给提问的人看（ai.chat），不带提示词与回答
	return &detail, nil
}
