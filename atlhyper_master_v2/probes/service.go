package probes

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/agentquery"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/serviceidentity"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

var log = logger.Module("Probes")

// 查询的回看与缓存：页面访客也能打开，同一份结果在缓存期内共用（dev / prod 共用 ClickHouse）
const (
	latestSince = 15 * time.Minute
	latestTTL   = 20 * time.Second
	barsTTL     = time.Minute
	seriesTTL   = time.Minute
	// settledTTL 已经过去的一段（终点早于现在 settledAfter 以上）结果不再变，缓存久一些
	settledTTL   = 10 * time.Minute
	settledAfter = 2 * time.Minute
)

// Service 见 Probes / TargetSource / StatusReader
type Service struct {
	repo   database.ProbeTargetRepository
	opened database.ProbeOpenedRepository
	// answered 各域名第一次有回应的时刻；outside 谁确认过从外面打得开。没接上为 nil（见 WithReach）
	answered database.ProbeOpenedRepository
	outside  database.ProbeOutsideRepository
	routes   RouteDomains
	// cmds 经 Agent 的只读查询（缓存与合并用 agentquery 同一份实现）；nil = 没接 Agent
	cmds *agentquery.Runner
	// snaps 最新快照（看探测结果发不发得出去）；nil = 不判断
	snaps SnapshotReader
	now   func() time.Time

	// recent 各集群最近一次 ProbeStatuses 读到的各域名连续失败次数（被连带对象的域名一层读它，不另查）
	recentMu sync.Mutex
	recent   map[string]recentFailures

	// history 各集群的历史看到哪了（以前打没打开成功过，见 opened.go）
	historyMu sync.Mutex
	history   map[string]openedHistory
	checked   map[string]map[string]bool // 历史里查过、没有过回应的域名（answered.go）
	// reachUnreadSince 以前有没有过回应，连着没查到从什么时候起
	reachUnreadSince map[string]time.Time
}

// recentFailures 一次读到的探测结果：这段时间有探测结果的域名 → 连续失败次数
type recentFailures struct {
	at       time.Time
	failures map[string]int
}

// NewProbeService 创建外部探测服务；cmds 为 nil 时页面与检测都没有探测结果（只有配置）；snaps 为 nil 时列表不带「为什么没有数据」
func NewProbeService(repo database.ProbeTargetRepository, opened database.ProbeOpenedRepository, routes RouteDomains, cmds CommandRunner, snaps SnapshotReader) *Service {
	s := &Service{repo: repo, opened: opened, routes: routes, snaps: snaps, now: time.Now, history: map[string]openedHistory{}}
	if cmds != nil {
		s.cmds = agentquery.NewAgentQueryRunner(cmds)
	}
	return s
}

// ShareQueries 改用全 Master 共用的查询执行器（相同的查询只查一次）；只在装配时调
func (s *Service) ShareQueries(r *agentquery.Runner) { s.cmds = r }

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
	rules := s.rules(ctx, clusterID, stored, latest)
	out := &model.ProbeList{Items: []model.ProbeItem{}, BarSeconds: model.ProbeBarSeconds, CertWarnDays: model.ProbeCertWarnDays, Reason: s.noDataReason(clusterID)}
	envs := s.envGroups(clusterID)
	for _, h := range sortedHosts(hosts) {
		item := buildItem(rules.of(h), latest[h], bars[h], now)
		item.EnvGroup = envs[h]
		out.Items = append(out.Items, item)
	}
	return out, nil
}

// envGroups 每个域名属于哪一组环境；读不到快照时都说不出来
func (s *Service) envGroups(clusterID string) map[string]string {
	if s.snaps == nil {
		return nil
	}
	snap, err := s.snaps.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil
	}
	return serviceidentity.NewEnvIndex(serviceidentity.SeenIn(snap)).OfHosts(snap.EntryRoutes())
}

// noDataReason Agent 自报探测结果发不出去时给原因；旧版 Agent 不报或读不到快照时不下结论
func (s *Service) noDataReason(clusterID string) string {
	if s.snaps == nil {
		return ""
	}
	snap, err := s.snaps.GetSnapshot(clusterID)
	if err != nil || snap == nil || snap.ProbeExport != cluster.ProbeExportNone {
		return ""
	}
	return model.ProbeReasonNoOTLPEndpoint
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
	rules := s.rules(ctx, clusterID, stored, latest)
	out := make([]model.ProbeHostStatus, 0, len(latest))
	failures := map[string]int{}
	s.dropOutdatedOutside(ctx, clusterID, rules, latest)
	for _, h := range sortedHosts(boolSet(latest)) {
		st := statusOf(rules.of(h), latest[h], now)
		out = append(out, st)
		if st.Known {
			failures[h] = st.ConsecutiveFailures
		}
	}
	s.recentMu.Lock()
	if s.recent == nil {
		s.recent = map[string]recentFailures{}
	}
	s.recent[clusterID] = recentFailures{at: now, failures: failures}
	s.recentMu.Unlock()
	return out, nil
}

// RecentProbeFailures 见 aiops.ProbeFailureSource：最近一次 ProbeStatuses（自带检测、探测条件每轮都读）读到的；不另查
func (s *Service) RecentProbeFailures(clusterID string, maxAge time.Duration) (map[string]int, bool) {
	s.recentMu.Lock()
	defer s.recentMu.Unlock()
	r, ok := s.recent[clusterID]
	if !ok || s.now().Sub(r.at) > maxAge {
		return nil, false
	}
	out := make(map[string]int, len(r.failures))
	for h, n := range r.failures {
		out[h] = n
	}
	return out, true
}

// ProbeHost 一个域名最近几次探测、最近一次的耗时与证书（故障链外部一环的证据；与探测页同一份查询与判断）
func (s *Service) ProbeHost(ctx context.Context, clusterID, host string) (*model.ProbeHostEvidence, error) {
	if !validHost(host) {
		return nil, fmt.Errorf("%w：域名不合格", ErrInvalidParams)
	}
	stored, err := s.stored(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	latest, err := s.latest(ctx, clusterID, stored)
	if err != nil {
		return nil, err
	}
	r := s.rules(ctx, clusterID, stored, latest, host).of(host)
	l := latest[host]
	it := buildItem(r, l, nil, s.now())
	out := &model.ProbeHostEvidence{Host: host, Attempts: []model.ProbeAttemptView{}, Last: it.Last, Cert: it.Cert,
		Criteria: criteriaOf(r), State: it.State, ConsecutiveFailures: it.ConsecutiveFailures}
	if l != nil {
		usual := usualContentType(l.Attempts, r.target.Expect)
		for _, a := range l.Attempts {
			got := r.outcomeOf(a)
			out.Attempts = append(out.Attempts, model.ProbeAttemptView{At: a.At, Path: a.Path, OK: got == outcomeOpened, Unverified: got == outcomeUnverified || got == outcomeInside,
				StatusCode: a.StatusCode, ErrorType: a.ErrorType, Responder: responderOf(a, usual)})
		}
	}
	return out, nil
}

// query 经指令通道查 Agent；缓存期内相同的查询共用结果，同时到达的只发一条指令（agentquery）。错误换成本包的两类
func (s *Service) query(ctx context.Context, clusterID string, p command.QueryProbesParams, ttl time.Duration, out any) error {
	err := s.cmds.RunInto(ctx, clusterID, command.ActionQueryProbes, p, ttl, out)
	var agentErr *agentquery.AgentError
	switch {
	case errors.Is(err, agentquery.ErrInvalidQuery):
		return fmt.Errorf("%w：%v", ErrInvalidParams, err)
	case errors.As(err, &agentErr):
		return &AgentQueryError{Code: agentErr.Code}
	}
	return err
}
