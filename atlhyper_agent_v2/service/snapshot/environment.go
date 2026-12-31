package snapshot

import (
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/cluster"
)

// environmentTimeout 认一次环境最多多久
const environmentTimeout = 30 * time.Second

// EnvironmentWatcher 定时看这个集群是什么样，快照带上最近一次的结果
type EnvironmentWatcher struct {
	k8s  repository.EnvironmentRepository
	data repository.StoredDataRepository // nil = 没有装遥测
	// logNamespaces 设了要收容器日志的命名空间；nil = 安装的清单没有告诉本程序
	logNamespaces []string
	scrapes       *cluster.CollectorScrapes // 采集器主动去抓哪几样；nil = 不知道
	now           func() time.Time

	mu       sync.Mutex
	latest   *cluster.Environment
	storedAt time.Time // 上次查库的时刻
}

// CollectorSettings 安装的清单告诉本程序的：收哪些命名空间的容器日志、采集器主动去抓哪几样；没有告诉的为 nil
type CollectorSettings struct {
	LogNamespaces []string
	Scrapes       *cluster.CollectorScrapes
}

// NewEnvironmentWatcher now 为 nil 用 time.Now（测试换成固定时钟）
func NewEnvironmentWatcher(k8s repository.EnvironmentRepository, data repository.StoredDataRepository, settings CollectorSettings, now func() time.Time) *EnvironmentWatcher {
	if now == nil {
		now = time.Now
	}
	return &EnvironmentWatcher{k8s: k8s, data: data, logNamespaces: settings.LogNamespaces, scrapes: settings.Scrapes, now: now}
}

// WithEnvironment 快照带上这个集群是什么样
func WithEnvironment(w *EnvironmentWatcher) SnapshotOption {
	return func(s *snapshotService) { s.environment = w }
}

// attachWatched 在自己的循环里查的几样（集群底层、这个集群是什么样）：快照只取最近一轮的结果
func (s *snapshotService) attachWatched(snapshot *cluster.ClusterSnapshot) {
	if s.environment != nil {
		snapshot.Environment = s.environment.Latest()
	}
	if s.platform != nil {
		s.platform.UpdateTargets(snapshot)
		snapshot.Platform = s.platform.Latest()
	}
	if s.middleware != nil {
		s.middleware.Observe(snapshot.Pods)
		snapshot.Middleware = s.middleware.Latest()
	}
}

// Run 立即看一次，之后每 cluster.EnvironmentEvery 一次，直到 ctx 结束
func (w *EnvironmentWatcher) Run(ctx context.Context) {
	ticker := time.NewTicker(cluster.EnvironmentEvery)
	defer ticker.Stop()
	for {
		w.CheckOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// CheckOnce 看一次。查库的那几样隔得久一些、没查到时留着上一次的
func (w *EnvironmentWatcher) CheckOnce(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, environmentTimeout)
	defer cancel()
	next := w.k8s.ReadEnvironment(ctx)
	next.CheckedAt = w.now().UTC()
	next.Scrapes = w.scrapes
	previous := w.Latest()
	if w.logNamespaces != nil {
		next.ContainerLogs = &cluster.ContainerLogSources{Namespaces: w.logNamespaces}
	}
	if previous != nil {
		next.Store = previous.Store
		if next.ContainerLogs != nil && previous.ContainerLogs != nil {
			next.ContainerLogs.Received = previous.ContainerLogs.Received
		}
	}
	if w.data != nil {
		// 每次都查：照体检页给的命令打开之后，一两分钟就该看得到
		if scrapes, err := w.data.IngressScrapes(ctx, cluster.EnvironmentIngressWindow); err != nil {
			log.Warn("认环境：入口抓得怎么样没查到", "err", err)
		} else {
			next.IngressScrapes = scrapes
		}
	}
	if w.data != nil && w.now().Sub(w.storedAt) >= cluster.EnvironmentStoreEvery {
		w.readStored(ctx, &next)
	}
	w.mu.Lock()
	w.latest = &next
	w.mu.Unlock()
}

func (w *EnvironmentWatcher) readStored(ctx context.Context, next *cluster.Environment) {
	usage, err := w.data.StoreUsage(ctx)
	if err != nil {
		log.Warn("认环境：库占了多少没查到", "err", err)
		return // 多半是库还没起来：下一轮再查
	}
	next.Store = usage
	if next.ContainerLogs != nil {
		sources, err := w.data.LogSources(ctx, cluster.EnvironmentLogWindow)
		if err != nil {
			log.Warn("认环境：日志从哪来没查到", "err", err)
			return
		}
		next.ContainerLogs.Received = sources
	}
	w.storedAt = w.now()
}

// Latest 最近一次的结果；还没看过为 nil
func (w *EnvironmentWatcher) Latest() *cluster.Environment {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.latest
}
