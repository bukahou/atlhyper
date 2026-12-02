package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// FigureToolName 在回答里放图的工具
const FigureToolName = "show_figure"

// ChainReader 事件的故障链（service.Query 满足）
type ChainReader interface {
	GetIncidentChain(ctx context.Context, incidentID string, now time.Time) (*model.IncidentChain, error)
}

type figureParams struct {
	Kind       string `json:"kind" jsonschema:"chain = 一起事件的故障链；series = 一个对象最近 1 小时的一条曲线；trace = 一条链路的瀑布图"`
	TraceID    string `json:"trace_id,omitempty" jsonschema:"kind = trace 时必填：链路的 traceId（从 query_traces 的结果里取）"`
	IncidentID string `json:"incident_id,omitempty" jsonschema:"kind = chain 时必填：事件编号"`
	Metric     string `json:"metric,omitempty" jsonschema:"kind = series 时必填：node.memory / node.cpu（节点）或 service.p95（服务）"`
	EntityKey  string `json:"entity_key,omitempty" jsonschema:"kind = series 时必填：实体键 namespace/type/name（节点是 _cluster/node/<名字> 或 /node/<名字>）"`
}

// 每种图看的权限：与网关上读同一份数据的接口一致
var figurePermissions = map[string]string{
	"chain":       toolkit.PermAIOpsRead,
	"trace":       toolkit.PermTracesRead,
	"node.memory": PermMetricsRead,
	"node.cpu":    PermMetricsRead,
	"service.p95": PermAPMSummaryRead,
}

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
			return entityKeyRef(p.EntityKey)
		},
		Description: "在回答里放一张图给用户看（故障链、一条曲线或一条链路的瀑布图），数据由系统取好直接显示，你只会收到一句确认。" +
			"需要让用户看到「怎么传过来的」「什么时候开始变的」「慢在哪一段」时用，每个回答最多放两三张。",
		Permission:  toolkit.PermAIOpsRead,
		Permissions: []string{toolkit.PermAIOpsRead, toolkit.PermTracesRead, PermMetricsRead, PermAPMSummaryRead},
		PermissionFor: func(p figureParams) string {
			switch p.Kind {
			case model.FigureKindChain:
				return figurePermissions["chain"]
			case model.FigureKindTrace:
				return figurePermissions["trace"]
			}
			if perm, ok := figurePermissions[p.Metric]; ok {
				return perm
			}
			return toolkit.PermAIOpsRead // metric 没给时也要有权限（处理函数随后会退回参数）
		},
		Refine: func(s *jsonschema.Schema) {
			s.Properties["kind"].Enum = []any{model.FigureKindChain, model.FigureKindSeries, model.FigureKindTrace}
			s.Properties["metric"].Enum = []any{"node.memory", "node.cpu", "service.p95"}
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
				return toolkit.WithFigure(fmt.Sprintf("已在回答里放了事件 %s 的故障链（%d 环）", p.IncidentID, len(c.Lanes)), model.Figure{Kind: model.FigureKindChain, Chain: c})
			case model.FigureKindSeries:
				s, err := figureSeries(snaps, clusterID, p.Metric, p.EntityKey)
				if err != nil {
					return "", err
				}
				return toolkit.WithFigure(fmt.Sprintf("已在回答里放了 %s 的 %s 曲线（%d 个点）", s.Entity.Name, p.Metric, len(s.Points)), model.Figure{Kind: model.FigureKindSeries, Series: s})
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
				return toolkit.WithFigure(fmt.Sprintf("已在回答里放了链路 %s 的瀑布图（%d 段，共 %.0f 毫秒）", p.TraceID, detail.SpanCount, detail.DurationMs), model.Figure{Kind: model.FigureKindTrace, Trace: detail})
			}
			return "", fmt.Errorf("%w：kind 只能是 chain、series 或 trace", toolkit.ErrInvalidParams)
		},
	})
}

// figureSeries 从快照里每分钟的预聚合取一条曲线
func figureSeries(snaps SnapshotReader, clusterID, metric, entityKey string) (*model.FigureSeries, error) {
	if metric == "" || entityKey == "" {
		return nil, fmt.Errorf("%w：kind = series 要给 metric 与 entity_key", toolkit.ErrInvalidParams)
	}
	snap, err := snaps.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	if snap == nil || snap.OTel == nil {
		return nil, fmt.Errorf("集群 %s 还没有指标数据", clusterID)
	}
	ns, typ, name := aiops.SplitEntityKey(entityKey)
	out := &model.FigureSeries{Metric: metric, Entity: model.ChainEntity{Key: entityKey, Kind: typ, Namespace: ns, Name: name}, Points: []model.FigurePoint{}}
	at := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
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
	}
	if len(out.Points) == 0 {
		return nil, fmt.Errorf("快照里没有 %s 的 %s（最近 1 小时）", entityKey, metric)
	}
	return out, nil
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
		return nil, fmt.Errorf("没有找到链路 %s", traceID)
	}
	detail.DropGenAIEventContent() // 图会给提问的人看（ai.chat），不带提示词与回答
	return &detail, nil
}
