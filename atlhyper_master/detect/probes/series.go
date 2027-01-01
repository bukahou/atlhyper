package probes

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// seriesWindows 曲线可选的窗口 → 回看与格宽（格数都在 Agent 的上限内）
var seriesWindows = map[string]struct{ since, bucket time.Duration }{
	"15m": {15 * time.Minute, time.Minute},
	"1h":  {time.Hour, time.Minute},
	"6h":  {6 * time.Hour, 5 * time.Minute},
	"24h": {24 * time.Hour, 30 * time.Minute},
	"7d":  {7 * 24 * time.Hour, 3 * time.Hour},
}

// DefaultSeriesWindow 曲线不指定窗口时（页面上顶栏选的是自定义起止时）
const DefaultSeriesWindow = "24h"

// Series 见 Probes
func (s *Service) Series(ctx context.Context, clusterID, host, window string) (*model.ProbeSeries, error) {
	if window == "" {
		window = DefaultSeriesWindow
	}
	w, ok := seriesWindows[window]
	if !ok {
		return nil, fmt.Errorf("%w：window 只能是 15m / 1h / 6h / 24h / 7d", ErrInvalidParams)
	}
	if !validHost(host) {
		return nil, fmt.Errorf("%w：域名不合格", ErrInvalidParams)
	}
	out, err := s.series(ctx, clusterID, host, window, w.since, w.bucket)
	if err != nil || out.Failed == 0 {
		return out, err
	}
	out.LastFailure = s.lastFailureIn(ctx, clusterID, host, w.since)
	return out, nil
}

// lastFailureIn 这个域名最近 since 里最近一次没打开的（与曲线同一段），是谁回的按最近几次里正常时的媒体类型比。
// 取不到（旧版 Agent 不认得这个查询、查询失败）时为 nil 并留日志：曲线照给，说明写不知道
func (s *Service) lastFailureIn(ctx context.Context, clusterID, host string, since time.Duration) *model.ProbeFailure {
	stored, err := s.stored(ctx, clusterID)
	if err != nil {
		log.Warn("读探测配置失败，不给最近一次没打开的", "cluster", clusterID, "host", host, "err", err)
		return nil
	}
	r := s.ruleFor(ctx, clusterID, host, stored)
	last, err := s.lastFailure(ctx, clusterID, host, since, r)
	if err != nil {
		log.Warn("取这段时间里最近一次没打开的失败", "cluster", clusterID, "host", host, "err", err)
		return nil
	}
	if last == nil {
		return nil
	}
	usual := ""
	if latest, err := s.latest(ctx, clusterID, stored); err == nil && latest[host] != nil {
		usual = usualContentType(latest[host].Attempts, r.target.Expect)
	}
	return failureOf(*last, usual)
}

// lastFailure 最近一次没打开的那次。4xx 还不算数的（一直，或直到第一次打开成功为止）不能当成没打开：
// 按期望查到的是这种时，换成 4xx 也不算没打开的查法再查一次
func (s *Service) lastFailure(ctx context.Context, clusterID, host string, since time.Duration, r rule) (*probe.Attempt, error) {
	expects := []string{r.target.Expect, probe.ExpectAnswered}
	if r.verifiedFrom.IsZero() {
		expects = expects[1:]
	}
	for _, expect := range expects {
		p := command.QueryProbesParams{SubAction: command.ProbesLastFailure, Host: host, Expect: expect, TimeWindow: command.TimeWindow{Since: since.String()}}
		var rows []probe.Attempt
		if err := s.query(ctx, clusterID, p, seriesTTL, &rows); err != nil {
			return nil, err
		}
		if len(rows) > 0 && r.outcomeOf(rows[0]) == outcomeFailed {
			return &rows[0], nil
		}
	}
	return nil, nil
}

// ProbeSeriesSince 一个域名最近 since、每格 bucket 的探测结果（故障链的「外部」一行按时间轴的步长取）
func (s *Service) ProbeSeriesSince(ctx context.Context, clusterID, host string, since, bucket time.Duration) (*model.ProbeSeries, error) {
	if !validHost(host) {
		return nil, fmt.Errorf("%w：域名不合格", ErrInvalidParams)
	}
	return s.series(ctx, clusterID, host, "", since, bucket)
}

// ProbeSeriesBetween 一个域名在 [from, to) 里、每格 bucket 的探测结果（故障链的「外部」一行只取事件那一段）。
// 这一段已经过去（终点早于现在）时缓存久一些：结果不会再变
func (s *Service) ProbeSeriesBetween(ctx context.Context, clusterID, host string, from, to time.Time, bucket time.Duration) (*model.ProbeSeries, error) {
	if !validHost(host) {
		return nil, fmt.Errorf("%w：域名不合格", ErrInvalidParams)
	}
	ttl := seriesTTL
	if to.Before(time.Now().Add(-settledAfter)) {
		ttl = settledTTL
	}
	w := command.TimeWindow{StartTime: from.UTC().Format(time.RFC3339), EndTime: to.UTC().Format(time.RFC3339)}
	return s.seriesIn(ctx, clusterID, host, "", w, bucket, ttl)
}

// series 按 since / bucket 取一个域名的分桶结果，失败次数按这个域名的规则（rule）
func (s *Service) series(ctx context.Context, clusterID, host, window string, since, bucket time.Duration) (*model.ProbeSeries, error) {
	return s.seriesIn(ctx, clusterID, host, window, command.TimeWindow{Since: since.String()}, bucket, seriesTTL)
}

func (s *Service) seriesIn(ctx context.Context, clusterID, host, window string, tw command.TimeWindow, bucket, ttl time.Duration) (*model.ProbeSeries, error) {
	stored, err := s.stored(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	out := &model.ProbeSeries{Host: host, Window: window, BucketSeconds: int(bucket / time.Second), Points: []model.ProbeSeriesPoint{}}
	if s.cmds == nil {
		return out, nil
	}
	p := command.QueryProbesParams{SubAction: command.ProbesSeries, Host: host, BucketSeconds: out.BucketSeconds, TimeWindow: tw}
	var rows []probe.HostBuckets
	if err := s.query(ctx, clusterID, p, ttl, &rows); err != nil {
		return nil, err
	}
	r := s.ruleFor(ctx, clusterID, host, stored)
	for _, row := range rows {
		if row.Host != host {
			continue
		}
		for _, b := range row.Buckets {
			failed, unverified := r.countsOf(b)
			pt := model.ProbeSeriesPoint{At: b.At, Count: b.Count, Failed: failed, Unverified: unverified, PhasesMs: b.Phases, TotalMs: b.TotalMs}
			out.Points = append(out.Points, pt)
			out.Count += pt.Count
			out.Failed += pt.Failed
			out.Unverified += pt.Unverified
		}
	}
	return out, nil
}
