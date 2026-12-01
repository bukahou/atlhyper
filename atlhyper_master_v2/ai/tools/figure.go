package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// FigureToolName 在回答里放图的工具
const FigureToolName = "show_figure"

// ChainReader 事件的故障链（service.Query 满足）
type ChainReader interface {
	GetIncidentChain(ctx context.Context, incidentID string, now time.Time) (*model.IncidentChain, error)
}

type figureParams struct {
	Kind       string `json:"kind" jsonschema:"chain = 一起事件的故障链；series = 一个对象最近 1 小时的一条曲线"`
	IncidentID string `json:"incident_id,omitempty" jsonschema:"kind = chain 时必填：事件编号"`
	Metric     string `json:"metric,omitempty" jsonschema:"kind = series 时必填：node.memory / node.cpu（节点）或 service.p95（服务）"`
	EntityKey  string `json:"entity_key,omitempty" jsonschema:"kind = series 时必填：实体键 namespace/type/name（节点是 _cluster/node/<名字> 或 /node/<名字>）"`
}

// 每种图看的权限：与网关上读同一份数据的接口一致
var figurePermissions = map[string]string{
	"chain":       toolkit.PermAIOpsRead,
	"node.memory": PermMetricsRead,
	"node.cpu":    PermMetricsRead,
	"service.p95": PermAPMSummaryRead,
}

// 图与网关共用的权限名（toolkit 里没有的两个）
const (
	PermMetricsRead    = "metrics.read"
	PermAPMSummaryRead = "apm.summary.read"
)

func figureTool(chains ChainReader, snaps SnapshotReader) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[figureParams]{
		Name: FigureToolName,
		Description: "在回答里放一张图给用户看（故障链或一条曲线），数据由系统取好直接显示，你只会收到一句确认。" +
			"需要让用户看到「怎么传过来的」或「什么时候开始变的」时用，每个回答最多放两三张。",
		Permission:  toolkit.PermAIOpsRead,
		Permissions: []string{toolkit.PermAIOpsRead, PermMetricsRead, PermAPMSummaryRead},
		PermissionFor: func(p figureParams) string {
			if p.Kind == model.FigureKindChain {
				return figurePermissions["chain"]
			}
			if perm, ok := figurePermissions[p.Metric]; ok {
				return perm
			}
			return toolkit.PermAIOpsRead // metric 没给时也要有权限（处理函数随后会退回参数）
		},
		Refine: func(s *jsonschema.Schema) {
			s.Properties["kind"].Enum = []any{model.FigureKindChain, model.FigureKindSeries}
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
			}
			return "", fmt.Errorf("%w：kind 只能是 chain 或 series", toolkit.ErrInvalidParams)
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
