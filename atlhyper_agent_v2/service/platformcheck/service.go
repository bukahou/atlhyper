// Package platformcheck 集群底层的检查：从 Agent 所在的那台节点往外，看各节点上的 Pod 连不连得上、
// 每个 API server 背后的 etcd 与每个 DNS 的 Pod 答不答。只报事实，出没出事由 Master 判。
//
// 文件分布：
//   - service.go   — 一轮检查的主流程、最近一轮的结果
//   - inputs.go    — 从快照里取出要查的东西（不另外请求 K8s）
//   - targets.go   — 每台节点挑哪几个 Pod 当目标
//   - reach.go     — 节点之间：先学后判、连着几轮不通
//   - endpoints.go — etcd 与 DNS：连着几轮不正常
package platformcheck

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/service"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
)

var log = logger.Module("PlatformCheck")

const (
	// roundTimeout 一轮的上限：短于两轮的间隔，到了还没查完的这一轮不算（不当成不通）
	roundTimeout = 25 * time.Second
	// 同时查几个：平时 minParallel；节点多时跟着加，免得都不通时一轮拖过时限
	minParallel = 16
	maxParallel = 128
	// keepTargets 快照采不全时，上一次采全的目标最多接着用多久
	keepTargets = 10 * time.Minute
)

// Options 创建检查服务要的东西
type Options struct {
	// PodNamespace / PodName Agent 自己的 Pod：从快照里认出它在哪台节点；为空 = 不在集群里跑，不知道
	PodNamespace, PodName string
	// Resolver 容器的 DNS 设置（ReadResolver）：集群域名与 DNS 的地址
	Resolver Resolver
}

type checkService struct {
	probes  repository.PlatformProbeRepository
	options Options
	now     func() time.Time

	inputs atomic.Pointer[inputs]
	latest atomic.Pointer[cluster.PlatformChecks]

	// 以下只在 CheckOnce 所在的那个循环里读写
	reach     *reachBook
	endpoints *endpointBook
}

// NewService 创建集群底层的检查
func NewService(probes repository.PlatformProbeRepository, options Options) service.PlatformCheckService {
	return newService(probes, options, time.Now)
}

func newService(probes repository.PlatformProbeRepository, options Options, now func() time.Time) *checkService {
	s := &checkService{probes: probes, options: options, now: now, reach: newReachBook(), endpoints: newEndpointBook()}
	s.latest.Store(&cluster.PlatformChecks{StartedAt: now()})
	return s
}

// UpdateTargets 见 service.PlatformCheckService
//
// Pod、节点、Service 有哪一类这一轮没采到（API server 或 etcd 出事时正是这样）就接着用上一次采全的：
// 底层坏了的时候不能连要查谁都忘了。最多用 keepTargets，再久就按现在的来
func (s *checkService) UpdateTargets(snapshot *cluster.ClusterSnapshot) {
	if last := s.inputs.Load(); last != nil && missingKind(snapshot) && s.now().Sub(last.at) < keepTargets {
		return
	}
	in := inputsOf(snapshot, s.options)
	in.at = s.now()
	s.inputs.Store(in)
}

// missingKind 要用的几类里有没有「以前采到过、这一轮没采到」的
func missingKind(snapshot *cluster.ClusterSnapshot) bool {
	for _, k := range snapshot.StaleKinds {
		switch k.Kind {
		case cluster.StaleKindPods, cluster.StaleKindNodes, cluster.StaleKindServices:
			if !k.LastSuccessAt.IsZero() {
				return true
			}
		}
	}
	return false
}

// Latest 见 service.PlatformCheckService
func (s *checkService) Latest() *cluster.PlatformChecks { return s.latest.Load() }

// CheckOnce 见 service.PlatformCheckService
func (s *checkService) CheckOnce(ctx context.Context) {
	in := s.inputs.Load()
	if in == nil {
		return // 还没有第一份快照：不知道查谁
	}
	started := s.now()
	picks := s.reach.pick(in, started)

	round, cancel := context.WithTimeout(ctx, roundTimeout)
	defer cancel()
	jobs := s.jobs(in, picks)
	results := runJobs(round, jobs)
	if ctx.Err() != nil {
		return // 停机途中：半轮的结果不要
	}

	got := collectRound(jobs, results)
	previous := s.latest.Load()
	next := &cluster.PlatformChecks{
		CheckedAt: s.now(), StartedAt: previous.StartedAt, FromNode: in.fromNode,
		Nodes:    s.reach.observe(in, picks, got, started),
		Etcd:     s.endpoints.observe(in.apiServers, got, started),
		EtcdSkip: in.apiServersSkip,
		DNS:      s.endpoints.observe(in.dns, got, started),
		DNSSkip:  in.dnsSkip,
	}
	s.endpoints.forget(in)
	logChanges(previous, next)
	s.latest.Store(next)
}

// job 要试的一次；key 在一轮里唯一
type job struct {
	key string
	try func(ctx context.Context) repository.Attempt
}

// jobs 这一轮要试的：每台节点自己、挑出的 Pod、每个 API server、每个 DNS 地址
func (s *checkService) jobs(in *inputs, picks map[string][]podTarget) []job {
	var out []job
	for _, n := range in.nodes {
		if n.ip != "" {
			out = append(out, job{key: nodeKey(n.name), try: func(ctx context.Context) repository.Attempt { return s.probes.ConnectKubelet(ctx, n.ip) }})
		}
		for _, p := range picks[n.name] {
			out = append(out, job{key: p.address, try: func(ctx context.Context) repository.Attempt { return s.probes.ConnectPod(ctx, p.address) }})
		}
	}
	for _, t := range in.apiServers {
		out = append(out, job{key: t.key(), try: func(ctx context.Context) repository.Attempt { return s.probes.CheckEtcd(ctx, t.address) }})
	}
	for _, t := range in.dns {
		out = append(out, job{key: t.key(), try: func(ctx context.Context) repository.Attempt { return s.probes.ResolveName(ctx, t.address, in.dnsName) }})
	}
	return out
}

// attempts 一轮里各次的结果；没来得及试的不在里面
type attempts map[string]repository.Attempt

// runJobs 并发试（有上限），全部结束才返回；到了时限还没试完的那些为 nil
func runJobs(ctx context.Context, jobs []job) []*repository.Attempt {
	results := make([]*repository.Attempt, len(jobs))
	slots := make(chan struct{}, min(max(len(jobs), minParallel), maxParallel))
	var wg sync.WaitGroup
	for i, j := range jobs {
		select {
		case <-ctx.Done():
			wg.Wait()
			return results
		case slots <- struct{}{}:
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			got := j.try(ctx)
			if ctx.Err() == nil { // 整轮到了时限才断的：不是它自己不通
				results[i] = &got
			}
		}()
	}
	wg.Wait()
	return results
}

func collectRound(jobs []job, results []*repository.Attempt) attempts {
	out := attempts{}
	for i, r := range results {
		if r != nil {
			out[jobs[i].key] = *r
		}
	}
	if missed := len(jobs) - len(out); missed > 0 {
		log.Warn("这一轮没来得及查完，没查到的不算", "missed", missed, "total", len(jobs))
	}
	return out
}

// logChanges 只在出事与恢复的那一轮各记一行
func logChanges(previous, next *cluster.PlatformChecks) {
	before := map[string]int{}
	for _, n := range previous.Nodes {
		before[n.Node] = n.FailStreak
	}
	for _, n := range next.Nodes {
		switch {
		case n.FailStreak == cluster.PlatformBadRounds && before[n.Node] < cluster.PlatformBadRounds:
			log.Warn("这台节点上的 Pod 连着几轮都连不上", "node", n.Node, "from", next.FromNode, "nodeOK", n.NodeOK, "tried", n.PodsTried)
		case n.FailStreak == 0 && before[n.Node] >= cluster.PlatformBadRounds:
			log.Info("这台节点上的 Pod 又连得上了", "node", n.Node, "from", next.FromNode)
		}
	}
}
