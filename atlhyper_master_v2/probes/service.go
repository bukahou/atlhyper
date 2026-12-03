package probes

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

var log = logger.Module("Probes")

// 查询的回看与缓存：页面访客也能打开，同一份结果在缓存期内共用（dev / prod 共用 ClickHouse）
const (
	latestSince    = 15 * time.Minute
	latestTTL      = 20 * time.Second
	barsTTL        = time.Minute
	seriesTTL      = time.Minute
	defaultTimeout = 30 * time.Second
)

// seriesWindows 曲线可选的窗口 → 回看与格宽（格数都在 Agent 的上限内）
var seriesWindows = map[string]struct{ since, bucket time.Duration }{
	"1h":  {time.Hour, time.Minute},
	"6h":  {6 * time.Hour, 5 * time.Minute},
	"24h": {24 * time.Hour, 30 * time.Minute},
	"7d":  {7 * 24 * time.Hour, 3 * time.Hour},
}

// DefaultSeriesWindow 曲线不指定窗口时
const DefaultSeriesWindow = "24h"

// Service 见 Probes / TargetSource / StatusReader
type Service struct {
	repo    database.ProbeTargetRepository
	routes  RouteDomains
	cmds    CommandRunner
	timeout time.Duration
	now     func() time.Time

	mu    sync.Mutex
	cache map[string]cached
	group singleflight.Group
}

type cached struct {
	data  json.RawMessage
	until time.Time
}

// NewProbeService 创建外部探测服务；cmds 为 nil 时页面与检测都没有探测结果（只有配置）
func NewProbeService(repo database.ProbeTargetRepository, routes RouteDomains, cmds CommandRunner) *Service {
	return &Service{repo: repo, routes: routes, cmds: cmds, timeout: defaultTimeout, now: time.Now, cache: map[string]cached{}}
}

// Targets 见 TargetSource：只给配置过的，其余 Agent 用默认值
func (s *Service) Targets(ctx context.Context, clusterID string) ([]probe.Target, error) {
	rows, err := s.repo.List(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	out := make([]probe.Target, 0, len(rows))
	for _, r := range rows {
		out = append(out, probe.Target{Host: r.Host, Path: r.Path, Expect: r.Expect, IntervalSeconds: r.IntervalSeconds, FailAfter: r.FailAfter})
	}
	return out, nil
}

// stored 库里配置过的，按域名
func (s *Service) stored(ctx context.Context, clusterID string) (map[string]*database.ProbeTarget, error) {
	rows, err := s.repo.List(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读探测配置: %w", err)
	}
	out := make(map[string]*database.ProbeTarget, len(rows))
	for _, r := range rows {
		out[r.Host] = r
	}
	return out, nil
}

// domains 集群的对外域名（路由映射里的，去掉通配）
func (s *Service) domains(ctx context.Context, clusterID string) (map[string]bool, error) {
	out := map[string]bool{}
	if s.routes == nil {
		return out, nil
	}
	mappings, err := s.routes.GetAllRouteMappings(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读路由映射: %w", err)
	}
	for _, m := range mappings {
		if m != nil && probeableHost(m.Domain) {
			out[m.Domain] = true
		}
	}
	return out, nil
}

// latestLookback 回看要够判出每个域名的连续失败门槛：最慢那个域名的「间隔 ×（门槛 + 1）」，至少 latestSince
func latestLookback(stored map[string]*database.ProbeTarget) time.Duration {
	d := latestSince
	for _, t := range stored {
		if need := time.Duration(t.IntervalSeconds*(t.FailAfter+1)) * time.Second; need > d {
			d = need
		}
	}
	return d
}

// latest 每个域名最近几次（次数够判最大的连续失败门槛，回看够最慢的配置）
func (s *Service) latest(ctx context.Context, clusterID string, stored map[string]*database.ProbeTarget) (map[string]*probe.HostLatest, error) {
	out := map[string]*probe.HostLatest{}
	if s.cmds == nil {
		return out, nil
	}
	p := command.QueryProbesParams{SubAction: command.ProbesLatest, Attempts: probe.MaxFailAfter,
		TimeWindow: command.TimeWindow{Since: latestLookback(stored).String()}}
	var rows []probe.HostLatest
	if err := s.query(ctx, clusterID, p, latestTTL, &rows); err != nil {
		return nil, err
	}
	for i := range rows {
		out[rows[i].Host] = &rows[i]
	}
	return out, nil
}

// List 见 Probes：路由里的域名与探测过的域名合在一起，按域名排
func (s *Service) List(ctx context.Context, clusterID string) (*model.ProbeList, error) {
	stored, err := s.stored(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	hosts, err := s.domains(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	latest, err := s.latest(ctx, clusterID, stored)
	if err != nil {
		return nil, err
	}
	bars := map[string][]probe.Bucket{}
	if s.cmds != nil {
		p := command.QueryProbesParams{SubAction: command.ProbesBars, BucketSeconds: model.ProbeBarSeconds,
			TimeWindow: command.TimeWindow{Since: (time.Duration(model.ProbeBarCount*model.ProbeBarSeconds) * time.Second).String()}}
		var rows []probe.HostBuckets
		if err := s.query(ctx, clusterID, p, barsTTL, &rows); err != nil {
			return nil, err
		}
		for _, r := range rows {
			bars[r.Host] = r.Buckets
		}
	}
	for h := range latest {
		hosts[h] = true
	}
	now := s.now()
	out := &model.ProbeList{Items: []model.ProbeItem{}, BarSeconds: model.ProbeBarSeconds, CertWarnDays: model.ProbeCertWarnDays}
	for _, h := range sortedHosts(hosts) {
		out.Items = append(out.Items, buildItem(effectiveTarget(h, stored), latest[h], bars[h], now))
	}
	return out, nil
}

// ProbeStatuses 见 StatusReader
func (s *Service) ProbeStatuses(ctx context.Context, clusterID string) ([]model.ProbeHostStatus, error) {
	stored, err := s.stored(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	latest, err := s.latest(ctx, clusterID, stored)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := make([]model.ProbeHostStatus, 0, len(latest))
	for _, h := range sortedHosts(boolSet(latest)) {
		out = append(out, statusOf(effectiveTarget(h, stored), latest[h], now))
	}
	return out, nil
}

// Series 见 Probes
func (s *Service) Series(ctx context.Context, clusterID, host, window string) (*model.ProbeSeries, error) {
	if window == "" {
		window = DefaultSeriesWindow
	}
	w, ok := seriesWindows[window]
	if !ok {
		return nil, fmt.Errorf("%w：window 只能是 1h / 6h / 24h / 7d", ErrInvalidParams)
	}
	if !validHost(host) {
		return nil, fmt.Errorf("%w：域名不合格", ErrInvalidParams)
	}
	return s.series(ctx, clusterID, host, window, w.since, w.bucket)
}

// ProbeSeriesSince 一个域名最近 since、每格 bucket 的探测结果（故障链的「外部」一行按时间轴的步长取）
func (s *Service) ProbeSeriesSince(ctx context.Context, clusterID, host string, since, bucket time.Duration) (*model.ProbeSeries, error) {
	if !validHost(host) {
		return nil, fmt.Errorf("%w：域名不合格", ErrInvalidParams)
	}
	return s.series(ctx, clusterID, host, "", since, bucket)
}

// series 按 since / bucket 取一个域名的分桶结果，失败次数按这个域名的期望（是否把 3xx 算打得开）
func (s *Service) series(ctx context.Context, clusterID, host, window string, since, bucket time.Duration) (*model.ProbeSeries, error) {
	stored, err := s.stored(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	expect := effectiveTarget(host, stored).Expect
	out := &model.ProbeSeries{Host: host, Window: window, BucketSeconds: int(bucket / time.Second), Points: []model.ProbeSeriesPoint{}}
	if s.cmds == nil {
		return out, nil
	}
	p := command.QueryProbesParams{SubAction: command.ProbesSeries, Host: host, BucketSeconds: out.BucketSeconds,
		TimeWindow: command.TimeWindow{Since: since.String()}}
	var rows []probe.HostBuckets
	if err := s.query(ctx, clusterID, p, seriesTTL, &rows); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Host != host {
			continue
		}
		for _, b := range r.Buckets {
			good := b.Class2
			if expect == probe.Expect2xx3xx {
				good += b.Class3
			}
			out.Points = append(out.Points, model.ProbeSeriesPoint{At: b.At, Count: b.Count, Failed: max(0, b.Count-good), PhasesMs: b.Phases, TotalMs: b.TotalMs})
		}
	}
	return out, nil
}

// query 经指令通道查 Agent；缓存期内相同的查询共用结果，同时到达的只发一条指令
func (s *Service) query(ctx context.Context, clusterID string, p command.QueryProbesParams, ttl time.Duration, out any) error {
	if err := p.Validate(); err != nil {
		return fmt.Errorf("%w：%v", ErrInvalidParams, err)
	}
	params := p.ToParams()
	keyJSON, _ := json.Marshal(params)
	key := clusterID + "|" + string(keyJSON)
	now := s.now()
	s.mu.Lock()
	if c, ok := s.cache[key]; ok && now.Before(c.until) {
		s.mu.Unlock()
		return json.Unmarshal(c.data, out)
	}
	s.mu.Unlock()

	v, err, _ := s.group.Do(key, func() (any, error) {
		res, err := s.cmds.ExecuteCommandSync(context.WithoutCancel(ctx), &model.CreateCommandRequest{
			ClusterID: clusterID, Action: command.ActionQueryProbes, Params: params, Source: command.SourceWeb,
		}, s.timeout)
		if err != nil {
			return nil, err
		}
		if !res.Success {
			code := res.Code
			if !command.IsKnownResultCode(code) {
				code = command.CodeFailed
			}
			log.Warn("Agent 探测查询失败", "cluster", clusterID, "command", res.CommandID, "code", code, "err", res.Error)
			return nil, &AgentQueryError{Code: code}
		}
		data := json.RawMessage(res.Output)
		s.mu.Lock()
		s.cache[key] = cached{data: data, until: s.now().Add(ttl)}
		for k, c := range s.cache { // 顺手清掉过期的，缓存不随时间增长
			if s.now().After(c.until) {
				delete(s.cache, k)
			}
		}
		s.mu.Unlock()
		return data, nil
	})
	if err != nil {
		return err
	}
	if err := json.Unmarshal(v.(json.RawMessage), out); err != nil {
		return fmt.Errorf("解析 Agent 的探测结果: %w", err)
	}
	return nil
}

func sortedHosts(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for h := range set {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

func boolSet[V any](m map[string]V) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}
