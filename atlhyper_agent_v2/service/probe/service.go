package probe

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/atlhyper_agent_v2/service"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/probe"
)

var log = logger.Module("Probe")

// 同时打几个域名：至少 minConcurrency，到期的域名多时跟着加到 maxConcurrency。
// 一轮要等所有探测结束；按固定的 8 个并发，超时的域名多时一轮就超过探测间隔（每个最多等一个超时）
const (
	minConcurrency = 8
	maxConcurrency = 64
)

// concurrencyFor 到期 n 个域名时的并发数：不超过 maxConcurrency 时一批打完，一轮最多约一个超时
func concurrencyFor(n int) int {
	return min(max(n, minConcurrency), maxConcurrency)
}

// HostSource 路由资源里的域名 → 后端（repository.RouteRepository 满足）
type HostSource interface {
	GetHostBackends(ctx context.Context) (map[string][]string, error)
}

// ConfigSource Master 上的探测配置（gateway.MasterGateway 满足）
type ConfigSource interface {
	GetProbeTargets(ctx context.Context) ([]probe.Target, error)
}

// probeService 见 service.ProbeService
type probeService struct {
	hosts   HostSource
	config  ConfigSource
	prober  Prober
	emitter Emitter

	mu         sync.Mutex
	configured []probe.Target       // 最近一次从 Master 拉到的配置
	targets    []probe.Target       // 合成好的目标
	next       map[string]time.Time // 每个域名下一次该打的时刻
	hostKnown  bool                 // 路由至少读到过一次
}

// NewProbeService 创建外部探测服务
func NewProbeService(hosts HostSource, config ConfigSource, prober Prober, emitter Emitter) service.ProbeService {
	return &probeService{hosts: hosts, config: config, prober: prober, emitter: emitter, next: map[string]time.Time{}}
}

// RefreshTargets 见 service.ProbeService
func (s *probeService) RefreshTargets(ctx context.Context) {
	hosts, err := s.hosts.GetHostBackends(ctx)
	if err != nil {
		log.Warn("读路由资源失败，沿用上一次的探测目标", "err", err)
	}
	configured, cerr := s.config.GetProbeTargets(ctx)
	if cerr != nil && !gateway.IsProtocolRejection(cerr) { // 协议版本被拒由网关统一记
		log.Warn("拉探测配置失败，沿用上一次的配置", "err", cerr)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if cerr == nil {
		s.configured = configured
	}
	if err != nil && s.hostKnown {
		return
	}
	s.hostKnown = s.hostKnown || err == nil
	before := len(s.targets)
	s.targets = composeTargets(hosts, s.configured)
	if len(s.targets) != before {
		log.Info("探测目标已更新", "count", len(s.targets))
	}
	// 不再探测的域名清掉排期
	keep := make(map[string]bool, len(s.targets))
	for _, t := range s.targets {
		keep[t.Host] = true
	}
	for h := range s.next {
		if !keep[h] {
			delete(s.next, h)
		}
	}
}

// due 到时间的目标，并排好它们的下一次
func (s *probeService) due(now time.Time) []probe.Target {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []probe.Target
	for _, t := range s.targets {
		if at, ok := s.next[t.Host]; ok && now.Before(at) {
			continue
		}
		s.next[t.Host] = now.Add(time.Duration(t.IntervalSeconds) * time.Second)
		out = append(out, t)
	}
	return out
}

// ProbeDue 见 service.ProbeService：并发打（有上限），一轮的结果一起发出
func (s *probeService) ProbeDue(ctx context.Context, now time.Time) {
	targets := s.due(now)
	if len(targets) == 0 {
		return
	}
	results := make([]Result, len(targets))
	sem := make(chan struct{}, concurrencyFor(len(targets)))
	var wg sync.WaitGroup
	for i, t := range targets {
		select {
		case <-ctx.Done():
			return
		case sem <- struct{}{}:
		}
		wg.Add(1)
		go func(i int, t probe.Target) {
			defer wg.Done()
			defer func() { <-sem }()
			results[i] = s.prober.Probe(ctx, t.Host, t.Path)
		}(i, t)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return // 关停途中：半轮的结果不发
	}

	failed := 0
	for _, r := range results {
		if r.ErrorType != "" {
			failed++
		}
	}
	if err := s.emitter.Emit(ctx, results); err != nil {
		log.Warn("探测结果发出失败（这一轮的数据缺失）", "targets", len(results), "err", err)
		return
	}
	log.Debug("探测完成", "targets", len(results), "failed", failed)
}

// Close 见 service.ProbeService
func (s *probeService) Close(ctx context.Context) error {
	return s.emitter.Shutdown(ctx)
}
