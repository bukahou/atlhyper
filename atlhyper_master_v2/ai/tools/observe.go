package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/truncate"
	"AtlHyper/model_v3/command"
	slomodel "AtlHyper/model_v3/slo"
)

// 观测查询返回给模型的上限（工具说明从这里渲染，⛔ 不在提示词里另写一份）
const (
	maxTraces = 10
	maxLogs   = 20
	// maxLogBodyRunes 日志正文截到多少个字符：与按名单收窄时 exception.message 的截法同一个数
	maxLogBodyRunes = command.AILogTextRunes
	maxSLOServices  = 50
	defaultSince    = "1h"
	// 链路列表怎么排
	traceSortNewest, traceSortSlowest = "newest", "slowest"
)

// sincePattern 时间范围：正整数 + m / h（Agent 按 Go 的时长解析）
const sincePattern = `^[1-9][0-9]*(m|h)$`

type queryTracesParams struct {
	TraceID       string  `json:"trace_id,omitempty" jsonschema:"打开这一条链路看里面每一段花了多久（编号取自链路列表、错误样例、日志的 traceId）；给了它时别的条件都不看"`
	Service       string  `json:"service,omitempty" jsonschema:"服务名"`
	Namespace     string  `json:"namespace,omitempty"`
	Environment   string  `json:"environment,omitempty"`
	Operation     string  `json:"operation,omitempty" jsonschema:"操作名，如 GET /api/v1/users"`
	Breakdown     string  `json:"breakdown,omitempty" jsonschema:"不列链路、按属性数个数：callers = 谁在请求它；slow = 慢请求差在哪；failed = 失败请求差在哪"`
	MinDurationMs float64 `json:"min_duration_ms,omitempty" jsonschema:"最小耗时（毫秒），找慢请求用"`
	Sort          string  `json:"sort,omitempty" jsonschema:"newest = 最近的在前（不填为它）；slowest = 最慢的在前，找偶尔很慢的那几次用"`
	StatusCode    string  `json:"status_code,omitempty" jsonschema:"某一个 HTTP 状态码，如 503"`
	StatusClass   string  `json:"status_class,omitempty" jsonschema:"一类 HTTP 状态码，如 5xx（所有服务端错误）、4xx；与 status_code 只给一个"`
	Since         string  `json:"since,omitempty" jsonschema:"最近多久，如 5m、1h、24h（不填为 1h）；只看最近一段时用它，与 start / end 只给一种"`
	Start         string  `json:"start,omitempty" jsonschema:"要看某一段时间（如用户说的 17:30–17:45）时的开始：RFC 3339，按用户的时区带偏移，如 2026-12-04T17:30:00+09:00；与 end 成对给"`
	End           string  `json:"end,omitempty" jsonschema:"那一段的结束（RFC 3339，带偏移）"`
}

type queryLogsParams struct {
	Query       string `json:"query,omitempty" jsonschema:"全文搜索关键词（模糊匹配日志正文）"`
	Service     string `json:"service,omitempty" jsonschema:"服务名"`
	Namespace   string `json:"namespace,omitempty"`
	Environment string `json:"environment,omitempty"`
	Level       string `json:"level,omitempty" jsonschema:"日志级别"`
	TraceID     string `json:"trace_id,omitempty" jsonschema:"按 TraceId 过滤（与链路关联）"`
	Since       string `json:"since,omitempty" jsonschema:"最近多久，如 15m、1h、24h（不填为 1h）；只看最近一段时用它，与 start / end 只给一种"`
	Start       string `json:"start,omitempty" jsonschema:"要看某一段时间（如用户说的 17:30–17:45）时的开始：RFC 3339，按用户的时区带偏移，如 2026-12-04T17:30:00+09:00；与 end 成对给"`
	End         string `json:"end,omitempty" jsonschema:"那一段的结束（RFC 3339，带偏移）"`
}

type querySLOParams struct {
	Domain string `json:"domain,omitempty" jsonschema:"入口的域名；也可以写背后的服务：namespace/service、事件主体的 namespace/ingress/name、只有名字。不填返回全部"`
	Window string `json:"window,omitempty" jsonschema:"时间窗口（不填为默认窗口）"`
}

func observeTools(d Deps) []*toolkit.Tool {
	since := func(s *jsonschema.Schema) { s.Properties["since"].Pattern = sincePattern }
	statusClasses := make([]any, 0, len(command.TraceStatusClasses))
	for c := range command.TraceStatusClasses {
		statusClasses = append(statusClasses, c)
	}
	slices.SortFunc(statusClasses, func(a, b any) int { return strings.Compare(a.(string), b.(string)) })
	return []*toolkit.Tool{
		toolkit.MustDefine(toolkit.Spec[queryTracesParams]{
			Name: "query_traces",
			Refs: func(p queryTracesParams) []toolkit.Ref { return serviceRefIn(p.Namespace, p.Service) },
			Description: fmt.Sprintf("查询 APM 分布式链路：可按服务、操作、耗时、状态码（某一个码或一类，如 5xx）过滤，返回链路摘要（耗时、Span 数、错误信息），最多 %d 条。"+
				"服务之间的调用、慢请求、报错的请求用它查。时间可以是最近一段（since），也可以是某一段（start / end，一段最长 %s，最早 %s 以前）。"+openTraceDescription+breakdownDescription,
				maxTraces, spanText(maxAbsoluteSpan), spanText(absoluteRetention), maxTraceSegments),
			Permission:  toolkit.PermTracesRead,
			Sensitivity: toolkit.S1Content,
			Label:       toolkit.LabelTraces,
			Refine: func(s *jsonschema.Schema) {
				since(s)
				s.Properties["status_class"].Enum = statusClasses
				s.Properties["sort"].Enum = []any{traceSortNewest, traceSortSlowest}
				s.Properties["breakdown"].Enum = []any{breakdownCallers, breakdownSlow, breakdownFailed}
				namespaceProp(s)
				environmentProp(s)
			},
			Handler: func(ctx context.Context, clusterID string, p queryTracesParams) (string, error) {
				if p.TraceID != "" {
					return openTrace(ctx, d, clusterID, p.TraceID)
				}
				window, err := commandWindow(p.Since, p.Start, p.End, time.Now())
				if err != nil {
					return "", err
				}
				if p.Breakdown != "" {
					return breakdownRequests(ctx, d, clusterID, p, window)
				}
				query := command.QueryTracesParams{
					SubAction: command.TraceListTraces, Limit: maxTraces,
					TimeWindow: window,
					Service:    p.Service, Namespace: p.Namespace, Operation: p.Operation, StatusCode: p.StatusCode, StatusClass: p.StatusClass, MinDurationMs: p.MinDurationMs,
					Env: envFilter(p.Environment),
				}
				if p.Sort == traceSortSlowest {
					query.Sort = command.TraceSortDurationDesc
				}
				if err := query.Validate(); err != nil {
					return "", fmt.Errorf("%w: %v", toolkit.ErrInvalidParams, err)
				}
				out, err := runCommand(ctx, d, &model.CreateCommandRequest{
					ClusterID: clusterID, Action: command.ActionQueryTraces, Source: command.SourceAI, Params: query.ToParams(),
				})
				if err != nil {
					return "", err
				}
				return clipTraces(withoutHidden(ctx, out))
			},
		}),
		toolkit.MustDefine(toolkit.Spec[queryLogsParams]{
			Name: "query_logs",
			Refs: func(p queryLogsParams) []toolkit.Ref { return serviceRefIn(p.Namespace, p.Service) },
			Description: fmt.Sprintf("查询 OpenTelemetry 结构化日志：全文搜索，按服务 / 级别 / TraceId 过滤，最多 %d 条，日志正文截到 %d 个字符。"+
				"属性只留结构字段（服务、K8s 对象、代码位置、异常类型与信息、HTTP 方法 / 路由 / 状态码、RPC、数据库与消息的系统与操作名），其余不给，每条的 droppedAttributes 是去掉的个数。"+
				"时间可以是最近一段（since），也可以是某一段（start / end，一段最长 %s，最早 %s 以前）。",
				maxLogs, maxLogBodyRunes, spanText(maxAbsoluteSpan), spanText(absoluteRetention)),
			Permission:  toolkit.PermLogsRead,
			Sensitivity: toolkit.S1Content,
			Label:       toolkit.LabelLogs,
			Refine: func(s *jsonschema.Schema) {
				since(s)
				s.Properties["level"].Enum = []any{"DEBUG", "INFO", "WARN", "ERROR"}
				namespaceProp(s)
				environmentProp(s)
			},
			Handler: func(ctx context.Context, clusterID string, p queryLogsParams) (string, error) {
				window, err := commandWindow(p.Since, p.Start, p.End, time.Now())
				if err != nil {
					return "", err
				}
				query := command.QueryLogsParams{
					Limit:      maxLogs,
					TimeWindow: window,
					Query:      p.Query, Service: p.Service, Namespace: p.Namespace, Level: p.Level, TraceID: p.TraceID, Env: envFilter(p.Environment),
					// 名单命名空间的日志由 Agent 在查询里就排除：总数与列出的都不含它们
					HiddenNamespaces: hiddenOf(ctx).Namespaces,
				}
				if err := query.Validate(); err != nil {
					return "", fmt.Errorf("%w: %v", toolkit.ErrInvalidParams, err)
				}
				out, err := runCommand(ctx, d, &model.CreateCommandRequest{
					ClusterID: clusterID, Action: command.ActionQueryLogs, Source: command.SourceAI, Params: query.ToParams(),
				})
				if err != nil {
					return "", err
				}
				return clipLogs(withoutHidden(ctx, out))
			},
		}),
		toolkit.MustDefine(toolkit.Spec[querySLOParams]{
			Name:        "query_slo",
			Description: sloDescription(),
			Mentions:    []toolkit.Mention{{Tools: []string{"query_traces", "query_service"}, Text: "服务之间的调用质量用 %s。"}},
			Permission:  toolkit.PermSLORead,
			Sensitivity: toolkit.S0Shape,
			Refine: func(s *jsonschema.Schema) {
				s.Properties["window"].Enum = anySlice(slomodel.Windows)
			},
			Refs: func(p querySLOParams) []toolkit.Ref {
				if p.Domain == "" {
					return nil
				}
				return []toolkit.Ref{{Kind: toolkit.RefIngress, Name: p.Domain}}
			},
			Handler: func(ctx context.Context, clusterID string, p querySLOParams) (string, error) {
				return querySLO(ctx, d, clusterID, p)
			},
		}),
	}
}

// clipTraces 链路最多留 maxTraces 条；解析不了报错（⛔ 原样交出）
func clipTraces(raw string) (string, error) {
	var traces []json.RawMessage
	if err := json.Unmarshal([]byte(raw), &traces); err != nil {
		return "", fmt.Errorf("解析链路结果失败: %w", err)
	}
	if len(traces) > maxTraces {
		traces = traces[:maxTraces]
	}
	return marshal(map[string]any{"traces": traces, "showing": len(traces)})
}

// clipLogs 日志最多留 maxLogs 条，正文按字符截断；解析不了报错（⛔ 原样交出）
func clipLogs(raw string) (string, error) {
	var qr struct {
		Logs  []json.RawMessage `json:"logs"`
		Total int64             `json:"total"`
	}
	if err := json.Unmarshal([]byte(raw), &qr); err != nil {
		return "", fmt.Errorf("解析日志结果失败: %w", err)
	}
	logs := make([]json.RawMessage, 0, min(len(qr.Logs), maxLogs))
	for _, entryRaw := range qr.Logs {
		if len(logs) == maxLogs {
			break
		}
		var entry map[string]any
		if err := json.Unmarshal(entryRaw, &entry); err != nil {
			return "", fmt.Errorf("解析日志条目失败: %w", err)
		}
		if body, ok := entry["body"].(string); ok {
			entry["body"] = truncate.Runes(body, maxLogBodyRunes, "(truncated)")
		}
		clipped, err := json.Marshal(entry)
		if err != nil {
			return "", err
		}
		logs = append(logs, clipped)
	}
	return marshal(map[string]any{
		"logs": logs, "total": qr.Total, "showing": len(logs),
		"hint": fmt.Sprintf("共 %d 条日志，显示最近 %d 条", qr.Total, len(logs)),
	})
}

func orDefaultString(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
