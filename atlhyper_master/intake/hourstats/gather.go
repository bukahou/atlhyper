// gather.go 凑齐一次查询要的各小时：存着的从库里读，差的几段向 Agent 现查。

package hourstats

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
	logmodel "AtlHyper/model_v3/log"
)

// errUseDirect 存着的不够用，或 Agent 给不了差的那几段：改为整段现查
var errUseDirect = errors.New("按小时的统计不够用")

// liveTTL 现查的那几段留多久：一页同时来的几个查询用同一份
const liveTTL = 30 * time.Second

// hourPayload 一份存着的内容：链路的、日志的、机器与网址的只有一个有值
type hourPayload struct {
	Traces  *apm.HourStats      `json:"traces,omitempty"`
	Logs    *logmodel.HourStats `json:"logs,omitempty"`
	History *history.HourStats  `json:"history,omitempty"`
}

// gathered 一次查询凑齐的各份（存着的与现查的不分）
type gathered struct {
	traces []*apm.HourStats
	logs   []*logmodel.HourStats
}

func (g *gathered) add(p hourPayload) {
	if p.Traces != nil {
		g.traces = append(g.traces, p.Traces)
	}
	if p.Logs != nil {
		g.logs = append(g.logs, p.Logs)
	}
}

// gather 凑齐 q 要的各份；凑不齐时为 errUseDirect
func (s *Service) gather(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration, q *question) (*gathered, error) {
	if !s.supports(req.ClusterID, groupRequests) {
		return nil, errUseDirect
	}
	gaps, ok := q.uncovered(s.has(req.ClusterID, q.parts))
	if !ok || !affordable(gaps) {
		return nil, errUseDirect
	}
	// AI 发起的指令都要留痕：没有要现查的段时照旧下发原来那一条
	if len(gaps) == 0 && req.Source != command.SourceWeb {
		return nil, errUseDirect
	}
	out := &gathered{}
	var mu sync.Mutex
	collect := func(p hourPayload) {
		mu.Lock()
		defer mu.Unlock()
		out.add(p)
	}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return s.loadStored(gctx, req.ClusterID, q, gaps, collect) })
	if len(gaps) > 0 {
		s.askLive(gctx, g, req, timeout, q.parts, gaps, collect)
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}
	return out, nil
}

// loadStored 读出存着的小时。落在 gaps 里的跳过（几份里有一份没存下的小时，整个小时现查，存着的几份不能再加一遍）
func (s *Service) loadStored(ctx context.Context, clusterID string, q *question, gaps []command.HourRange, collect func(hourPayload)) error {
	for _, part := range q.parts {
		rows, err := s.repo.Load(ctx, clusterID, part, ceilHour(q.from), q.to)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			log.Warn("读按小时的统计失败，改为整段现查", "cluster", clusterID, "part", part, "err", err)
			return errUseDirect
		}
		used := 0
		for i := range rows {
			hour := rows[i].Hour
			if hour.Add(time.Hour).After(q.to) || slices.ContainsFunc(gaps, func(g command.HourRange) bool { return !hour.Before(g.From) && hour.Before(g.To) }) {
				continue
			}
			used++
			if len(rows[i].Payload) == 0 {
				continue
			}
			p, err := unpack[hourPayload](rows[i].Payload)
			if err != nil || rows[i].Scheme != schemeOf(part) {
				log.Warn("存着的按小时的统计读不了，改为整段现查", "cluster", clusterID, "part", part, "hour", hour, "err", err)
				return errUseDirect
			}
			collect(p)
		}
		if used != coveredHours(q.span, gaps) { // 目录里有、库里没有：别少算
			return errUseDirect
		}
	}
	return nil
}

// coveredHours 这段时间里不用现查的整点有几个
func coveredHours(w span, gaps []command.HourRange) int {
	total := w.to.Sub(w.from)
	for _, g := range gaps {
		total -= g.To.Sub(g.From)
	}
	return int(total / time.Hour)
}

// askLive 现查差的几段。页面的一份一条：同一页的几个查询要同一份时只查一次；
// AI 的合成一条、照原来的下发者与编号发：每次工具调用在指令历史里仍是一条
func (s *Service) askLive(ctx context.Context, g *errgroup.Group, req *model.CreateCommandRequest, timeout time.Duration, parts []string, gaps []command.HourRange, collect func(hourPayload)) {
	if req.Source != command.SourceWeb {
		g.Go(func() error {
			own := *req
			own.Params = hourParams(req.Action, parts, gaps, false).ToParams()
			res, err := counted{s}.ExecuteCommandSync(ctx, &own, timeout)
			if err != nil {
				return err
			}
			if !res.Success {
				return s.liveFailed(req.ClusterID, res.Code)
			}
			return collectLive(req.Action, []byte(res.Output), collect)
		})
		return
	}
	for _, part := range parts {
		g.Go(func() error {
			raw, err := s.live.Run(ctx, req.ClusterID, req.Action, hourParams(req.Action, []string{part}, gaps, false), liveTTL)
			var failed *agentquery.AgentError
			if errors.As(err, &failed) {
				return s.liveFailed(req.ClusterID, failed.Code)
			}
			if err != nil {
				return err
			}
			return collectLive(req.Action, raw, collect)
		})
	}
}

// liveFailed Agent 没给出差的几段：超时照实报（整段现查只会更久），其余改为整段现查
func (s *Service) liveFailed(clusterID, code string) error {
	switch code {
	case command.CodeInvalidParams:
		s.markUnsupported(clusterID, groupRequests)
	case command.CodeTimeout:
		return fmt.Errorf("现查没存下的几段: %w", context.DeadlineExceeded)
	}
	return errUseDirect
}

// hourParams 按小时的查询参数
func hourParams(action string, parts []string, ranges []command.HourRange, background bool) command.QueryParams {
	p := command.HourStatsParams{Parts: parts, Ranges: ranges, Background: background}
	switch action {
	case command.ActionQueryLogs:
		p.Parts = logPartsFor(parts)
		return command.QueryLogsParams{SubAction: command.LogsHourStats, HourStatsParams: p}
	case command.ActionQueryMetrics:
		return command.QueryMetricsParams{SubAction: command.MetricsHourStats, HourStatsParams: p}
	}
	return command.QueryTracesParams{SubAction: command.TraceHourStats, HourStatsParams: p}
}

// logPartsFor 存的「日志」一份向 Agent 要时叫 levels，其余原样
func logPartsFor(parts []string) []string {
	out := slices.Clone(parts)
	for i, p := range out {
		if p == partLogs {
			out[i] = logmodel.HourPartLevels
		}
	}
	return out
}

// collectLive Agent 给的按小时的统计；取法的版本不同、行数到了上限的不能拿来合
func collectLive(action string, raw []byte, collect func(hourPayload)) error {
	p, err := decodeAnswer(action, raw)
	if err != nil {
		log.Warn("Station 给的按小时的统计用不了，改为整段现查", "err", err)
		return errUseDirect
	}
	collect(p)
	return nil
}

var (
	errOtherScheme = errors.New("取法的版本不同")
	errTruncated   = errors.New("行数到了上限")
)

func decodeAnswer(action string, raw []byte) (hourPayload, error) {
	var p hourPayload
	scheme, want, cut := 0, 0, false
	switch action {
	case command.ActionQueryLogs:
		p.Logs = &logmodel.HourStats{}
		if err := json.Unmarshal(raw, p.Logs); err != nil {
			return p, err
		}
		scheme, want, cut = p.Logs.Scheme, logmodel.HourStatsScheme, p.Logs.Truncated
	case command.ActionQueryMetrics:
		p.History = &history.HourStats{}
		if err := json.Unmarshal(raw, p.History); err != nil {
			return p, err
		}
		scheme, want, cut = p.History.Scheme, history.Scheme, p.History.Truncated
	default:
		p.Traces = &apm.HourStats{}
		if err := json.Unmarshal(raw, p.Traces); err != nil {
			return p, err
		}
		scheme, want, cut = p.Traces.Scheme, apm.HourStatsScheme, p.Traces.Truncated
	}
	switch {
	case scheme != want:
		return p, fmt.Errorf("%w：Station 是第 %d 版，这里是第 %d 版", errOtherScheme, scheme, want)
	case cut:
		return p, errTruncated
	}
	return p, nil
}

// pack / unpack 存进库里的写法（一小时的 hourPayload、一天的 history.DayStats）：JSON 再压缩
func pack(payload any) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func unpack[T any](b []byte) (T, error) {
	var p T
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return p, err
	}
	defer zr.Close()
	raw, err := io.ReadAll(zr)
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal(raw, &p)
}
