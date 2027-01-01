// Package genai 「AI 应用」页：集群里调用大模型的服务（含 AtlHyper 自己）。
// 数来自链路里按 OpenTelemetry 大模型约定记的段，经 Agent 查 ClickHouse；这里只组装，不另存。
package genai

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
)

// Source 经 Agent 的只读查询（带缓存与合并；网关的观测查询满足）
type Source interface {
	Run(ctx context.Context, clusterID, action string, query command.QueryParams, ttl time.Duration) (json.RawMessage, error)
}

// 缓存多久：汇总看的是一段时间，晚一分钟无妨；一次调用的段写完就不变
const (
	usesTTL    = time.Minute
	dailyTTL   = 5 * time.Minute
	callTTL    = 5 * time.Minute
	historyTTL = 10 * time.Minute
	// historyWindow 「平时」往回看多久
	historyWindow = 30 * 24 * time.Hour
	// defaultCallLimit / maxCallLimit 「最近的调用」默认与最多几条
	defaultCallLimit = 50
	maxCallLimit     = 500
	// summaryLimit 汇总最多统计几次调用（超出时 Truncated）：指令的条数上限
	summaryLimit = command.MaxTraceLimit
)

// Service 组装「AI 应用」页的数
type Service struct {
	src Source
	own OwnTools // AtlHyper 自己的工具与不在链路里的记录（SetOwn 接上）
}

// NewGenAIService 创建 AI 应用的组装服务
func NewGenAIService(src Source) *Service { return &Service{src: src} }

func window(from, to time.Time) command.TimeWindow {
	return command.TimeWindow{StartTime: from.UTC().Format(time.RFC3339), EndTime: to.UTC().Format(time.RFC3339)}
}

func (s *Service) query(ctx context.Context, clusterID string, p command.QueryTracesParams, ttl time.Duration, out any) error {
	raw, err := s.src.Run(ctx, clusterID, command.ActionQueryTraces, p, ttl)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("解析 %s 的结果: %w", p.SubAction, err)
	}
	return nil
}

// Uses 时间范围里的汇总、每个时间桶、按用途、出错原因，加上到 to 为止最近 7 天每天的 token（按 loc 的日历切天；nil = UTC）
func (s *Service) Uses(ctx context.Context, clusterID string, from, to time.Time, filter model.GenAIUsesFilter, loc *time.Location) (*model.GenAIUses, error) {
	if loc == nil {
		loc = time.UTC
	}
	var calls apm.GenAICallList
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return s.query(gctx, clusterID, command.QueryTracesParams{SubAction: command.TraceGenAICalls, TimeWindow: window(from, to), Limit: summaryLimit}, usesTTL, &calls)
	})
	dayStart := startOfDay(to, loc).AddDate(0, 0, -(dailyDays - 1))
	var daily []apm.GenAIDailyUsage
	p := command.QueryTracesParams{SubAction: command.TraceGenAIUses, TimeWindow: window(dayStart, to)}
	if loc != time.UTC {
		p.TZ = loc.String()
	}
	g.Go(func() error { return s.query(gctx, clusterID, p, dailyTTL, &daily) })
	if err := g.Wait(); err != nil {
		return nil, err
	}
	out := BuildUses(&calls, daily, from, to, filter, loc)
	out.Tools = s.tools(ctx, clusterID, &calls, daily, model.GenAIOwnQuery{ClusterID: clusterID, From: from.UTC(), To: to.UTC()}, filter)
	return &out, nil
}

// startOfDay t 在 loc 的日历里那一天的零点
func startOfDay(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// Calls 「最近的调用」：可按命名空间、服务、模型与用途键筛，新的在前
func (s *Service) Calls(ctx context.Context, clusterID string, from, to time.Time, filter model.GenAICallsFilter, limit int) (*model.GenAICallList, error) {
	if limit <= 0 {
		limit = defaultCallLimit
	}
	if limit > maxCallLimit {
		limit = maxCallLimit
	}
	var rows apm.GenAICallList
	p := command.QueryTracesParams{SubAction: command.TraceGenAICalls, TimeWindow: window(from, to), Service: filter.Service, Limit: summaryLimit}
	if err := s.query(ctx, clusterID, p, usesTTL, &rows); err != nil {
		return nil, err
	}
	return BuildCallList(&rows, filter, limit), nil
}

// BuildCallList 按命名空间、服务、模型（与汇总同一个 matchesFilter）与用途键筛、取前 limit 条
func BuildCallList(rows *apm.GenAICallList, filter model.GenAICallsFilter, limit int) *model.GenAICallList {
	out := &model.GenAICallList{Items: []model.GenAICallItem{}, Truncated: rows.Truncated}
	same := model.GenAIUsesFilter{Namespace: filter.Namespace, Service: filter.Service, Model: filter.Model, Env: filter.Env}
	for _, r := range rows.Calls {
		u := rowUse(r)
		if !matchesFilter(r, same) || (filter.Use != "" && u.Key != filter.Use) {
			continue
		}
		if len(out.Items) == limit {
			out.Truncated = true
			break
		}
		item := model.GenAICallItem{
			TraceID: r.TraceID, SpanID: r.SpanID, Use: u, StartedAt: r.StartedAt.UTC().Format(time.RFC3339Nano),
			DurationMs: r.DurationMs, Rounds: r.Rounds, Tools: r.Tools, Tokens: tokenSum(r.Tokens), Models: r.Models, Failed: r.Failed,
		}
		if item.Models == nil {
			item.Models = []string{}
		}
		if reasons := callReasons(r.Failed, r.ErrorTypes, r.FinishReasons); len(reasons) > 0 {
			item.Reason = reasons[0]
		}
		out.Items = append(out.Items, item)
	}
	return out
}

// Call 一次调用的每一步与平时（平时取这个服务最近 30 天的调用里同一用途的）
func (s *Service) Call(ctx context.Context, clusterID, traceID, spanID, service string) (*model.GenAICall, error) {
	var spans apm.GenAICallSpans
	p := command.QueryTracesParams{SubAction: command.TraceGenAICall, Service: service, TraceID: traceID}
	if err := s.query(ctx, clusterID, p, callTTL, &spans); err != nil {
		return nil, err
	}
	f, err := factsOf(&spans)
	if err != nil {
		return nil, err
	}
	// 「平时」只取同一用途的（服务、命名空间、用途都相同），由 Agent 筛好；多取一次，这一次本身可能在里面
	var history apm.GenAICallList
	now := time.Now()
	hp := command.QueryTracesParams{SubAction: command.TraceGenAICalls, Service: service, Namespace: f.use.Namespace,
		TimeWindow: window(now.Add(-historyWindow), now.Truncate(time.Hour)), Limit: usualBasis + 1}
	if env := f.use.Environment; env != "" { // 报了环境才只取这个环境的（没报时与以前一样不分）
		hp.Env = &env
	}
	if f.use.Agent != "" {
		hp.Agent = f.use.Agent
	} else {
		hp.Entry = f.use.Entry
	}
	if err := s.query(ctx, clusterID, hp, historyTTL, &history); err != nil {
		return nil, err
	}
	return BuildCall(&spans, spanID, history.Calls)
}

// Content 一次调用每一轮的提示词和回答（服务采集了才有；不缓存：要权限、记审计，每次都现查）
func (s *Service) Content(ctx context.Context, clusterID, traceID, service string) (*model.GenAIContent, error) {
	var spans apm.GenAICallSpans
	p := command.QueryTracesParams{SubAction: command.TraceGenAIContent, Service: service, TraceID: traceID}
	if err := s.query(ctx, clusterID, p, 0, &spans); err != nil {
		return nil, err
	}
	return BuildContent(&spans)
}
