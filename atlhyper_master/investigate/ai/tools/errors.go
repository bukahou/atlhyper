package tools

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// 错误分组：调错误页同一个入口（errorgroups.ErrorGroups）。样例信息、被调的路径与对端、堆栈、样例请求的日志是内容级：
// 按调用者有没有 traces.read / logs.read、且不超过通道上限给（与页面同一条规则：errorgroups 里的 ErrorCallView 等）
const (
	maxErrorGroups    = 20 // 列表最多给几种
	maxErrorSeries    = 60 // 详情的曲线最多几点
	maxErrorSamples   = 3
	maxErrorStack     = 8
	maxErrorEpisodes  = 5
	errorsMaxWindow   = 7 * 24 * time.Hour // 与错误页同一个上限
	errorsDefaultSpan = time.Hour
)

const (
	errorsActionList   = "list"
	errorsActionDetail = "detail"
)

type queryErrorsParams struct {
	Action      string `json:"action" jsonschema:"list = 这段时间出过的错误（按次数从多到少）；detail = 一种错误的详情（按指纹）"`
	Fingerprint string `json:"fingerprint,omitempty" jsonschema:"detail 必填：错误的指纹（16 位十六进制，从 list、事件详情或事件上下文里取）"`
	Service     string `json:"service,omitempty" jsonschema:"list：只看这个服务（链路里的服务名）"`
	Namespace   string `json:"namespace,omitempty" jsonschema:"list：只看这个命名空间"`
	Environment string `json:"environment,omitempty"`
	State       string `json:"state,omitempty" jsonschema:"list：只看这种状态"`
	Since       string `json:"since,omitempty" jsonschema:"最近多久，如 15m、1h、24h、7d（不填为 1h）；与 start / end 只给一种"`
	Start       string `json:"start,omitempty" jsonschema:"某一段时间的开始（RFC 3339，按用户的时区带偏移，如 2026-12-04T17:30:00+09:00）；与 end 成对给"`
	End         string `json:"end,omitempty" jsonschema:"某一段时间的结束（RFC 3339，带偏移）"`
}

func errorsTool(d Deps) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[queryErrorsParams]{
		Name: "query_errors",
		Description: fmt.Sprintf("错误分组，与错误页同一份：同一个服务里错误类型与出错的操作相同的合成一种。"+
			"list：这段时间出过的每一种（服务、类型、出错的操作、是不是调用别人出的错、最常见的状态码、次数、影响的请求、状态：新出现 / 又出现 / 在变多 / 持续 / 已知、"+
			"第一次与最近一次出现、关联的事件），按次数从多到少最多 %d 种，另有这段时间的汇总；"+
			"detail：一种错误的详情（按指纹）：次数曲线（最多 %d 点）、出错的请求在 Pod / 版本 / 节点上的分布、同一段时间被终止的容器、以前出现过的几回，"+
			"有权限时再给样例（信息、链路编号，可再按链路编号查日志）与堆栈。时间范围最多 %d 天。"+
			"「最多的错误是哪一种」「这种错误什么时候开始的」用它，不要只搜 ERROR 日志。",
			maxErrorGroups, maxErrorSeries, int(errorsMaxWindow.Hours()/24)),
		Permission:  toolkit.PermAPMSummaryRead,
		Sensitivity: toolkit.S0Shape,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["action"].Enum = []any{errorsActionList, errorsActionDetail}
			s.Properties["state"].Enum = anySlice(model.ErrorStates)
			s.Properties["since"].Pattern = errorsSincePattern
			environmentProp(s)
		},
		Refs: func(p queryErrorsParams) []toolkit.Ref { return serviceRef(p.Service) },
		Handler: func(ctx context.Context, clusterID string, p queryErrorsParams) (string, error) {
			if d.Errors == nil {
				return "", errNotWired("错误分组")
			}
			from, to, err := absoluteOrSince(p.Since, p.Start, p.End, errorsDefaultSpan, errorsMaxWindow, time.Now())
			if err != nil {
				return "", err
			}
			content := toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermTracesRead, Sensitivity: toolkit.S1Content})
			switch p.Action {
			case errorsActionDetail:
				if !model.ValidErrorFingerprint(p.Fingerprint) {
					return "", fmt.Errorf("%w：detail 要给 16 位十六进制的指纹", toolkit.ErrInvalidParams)
				}
				logs := toolkit.FieldAllowed(ctx, toolkit.Access{Permission: toolkit.PermLogsRead, Sensitivity: toolkit.S1Content})
				detail, err := d.Errors.Detail(ctx, errorgroups.DetailQuery{ClusterID: clusterID, Fingerprint: p.Fingerprint, From: from, To: to,
					CanReadContent: content, CanReadLogs: logs})
				if errors.Is(err, model.ErrErrorGroupNotFound) {
					return "", fmt.Errorf("%w：没有指纹为 %s 的错误", toolkit.ErrNotFound, p.Fingerprint)
				}
				if err != nil {
					return "", fmt.Errorf("读错误详情失败: %w", err)
				}
				return marshal(errorDetailForModel(detail))
			default:
				list, err := d.Errors.List(ctx, errorgroups.ListQuery{ClusterID: clusterID, From: from, To: to, Service: p.Service, State: p.State, Env: envFilter(p.Environment),
					CanReadContent: content, Hidden: hiddenOf(ctx)})
				if err != nil {
					return "", fmt.Errorf("读错误分组失败: %w", err)
				}
				return marshal(errorListForModel(list, p.Namespace))
			}
		},
	})
}

// errorsSincePattern 错误页的 since 写法（正整数 + m / h / d）
const errorsSincePattern = `^[1-9][0-9]*(m|h|d)$`

func errorListForModel(list *model.ErrorGroupList, namespace string) map[string]any {
	items := make([]model.ErrorGroupItem, 0, min(len(list.Items), maxErrorGroups))
	for _, it := range list.Items {
		if namespace != "" && it.Namespace != namespace {
			continue
		}
		it.Series = nil // 曲线只在详情里给
		items = append(items, it)
		if len(items) == maxErrorGroups {
			break
		}
	}
	return map[string]any{
		"from": list.From, "to": list.To, "summary": list.Summary, "items": items, "showing": len(items),
		"truncated": list.Truncated, "contentHidden": list.ContentHidden, "rules": list.Rules,
	}
}

func errorDetailForModel(d *model.ErrorGroupDetail) map[string]any {
	g := d.Group
	series := g.Series
	if len(series) > maxErrorSeries {
		series = series[len(series)-maxErrorSeries:]
	}
	g.Series = nil
	out := map[string]any{
		"group": g, "quiet": d.Quiet, "from": d.From, "to": d.To,
		"series":     map[string]any{"stepSeconds": d.StepSeconds, "counts": series},
		"dimensions": d.Dimensions, "dimensionsOnly": d.DimensionsOnly, "kills": d.Kills, "contentHidden": d.Locks.Content, "logsHidden": d.Locks.Logs,
	}
	if len(d.Samples) > 0 {
		out["samples"] = d.Samples[:min(len(d.Samples), maxErrorSamples)]
	}
	if d.Stack != nil {
		frames := d.Stack.Frames
		out["stackTop"] = frames[:min(len(frames), maxErrorStack)]
	}
	if len(d.Logs) > 0 {
		out["sampleLogs"] = d.Logs[:min(len(d.Logs), maxLogs)]
	}
	if len(d.Episodes) > 0 {
		out["episodes"] = d.Episodes[:min(len(d.Episodes), maxErrorEpisodes)]
	}
	return out
}
