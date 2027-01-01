package releasecompare

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/detect/aiops/sustained"
	"AtlHyper/atlhyper_master/intake/apmwindow"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

var watchLog = logger.Module("ReleaseWatch")

const (
	// FollowFor 一次发布之后跟多久：变差了的在这段时间里看好了没有；更早的只照当时算的写
	FollowFor = 24 * time.Hour
	// MaxQueriesPerRound 一个集群一轮（一分钟）最多查几次，其余的下一轮接着；同一个集群同时只有一条在查
	MaxQueriesPerRound = 6

	watchEvery = time.Minute
	// roundTimeout 一个集群一轮最多看这么久：查询卡住时到点放手，下一轮照常开始
	roundTimeout = 45 * time.Second
	// ingestDelay 一段时间过完再等这么久才查：请求的记录到 ClickHouse 要一会儿
	ingestDelay = time.Minute
	// giveUpAfter 满 Side 之后再过这么久还查不到就不再试
	giveUpAfter = 6 * time.Hour
	// maxFollowed 一个集群最多跟几条发布
	maxFollowed = 500
	// 查失败后隔多久再试：从一分钟起一次翻一倍，最多这么久
	maxRetryAfter = 16 * time.Minute
)

// ReleaseLog 发布的记录与它们身上存着的前后对比（database.ChangeEventRepository 满足）
type ReleaseLog interface {
	List(ctx context.Context, q database.ChangeEventQuery) ([]database.ChangeEvent, error)
	SetReleaseCheck(ctx context.Context, ids []string, check string) error
}

// Clusters 有哪些集群在线、它们最新的快照（datahub.Store 满足）
type Clusters interface {
	ListAgents() ([]agentmodel.AgentInfo, error)
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// WatchDeps 依赖；Now 为空时用 time.Now
type WatchDeps struct {
	Releases ReleaseLog
	Clusters Clusters
	APM      apmwindow.Querier
	// Hours 主控存着的按小时的统计：高过平时上沿的，看是不是前几天这个时候都这样、是不是只因为慢的接口用得多了；nil = 不看
	Hours aiops.ServiceHourReader
	Now   func() time.Time
}

// Watcher 每次发布之后看有没有变差：满 VerdictMinDuration 先看一次，满 Side（或后一版顶掉它）再看一次定下来，结果写回那条发布。
// 要做什么每一轮都从库里读出来，主控重启、Station 断线之后照样补得上；内存里只有查失败之后等到什么时候再试
type Watcher struct {
	d      WatchDeps
	round  time.Duration
	cancel context.CancelFunc
	mu     sync.Mutex
	retry  map[string]retryState // 集群 → 查失败之后等到什么时候再试
	wg     sync.WaitGroup
}

type retryState struct {
	after time.Duration
	until time.Time
}

// NewReleaseWatcher 创建 Watcher；Start 之后每分钟看一遍
func NewReleaseWatcher(d WatchDeps) *Watcher {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Watcher{d: d, round: roundTimeout, retry: map[string]retryState{}}
}

// Start 开始每分钟看一遍；随 ctx 或 Stop 结束
func (w *Watcher) Start(ctx context.Context) {
	ctx, w.cancel = context.WithCancel(ctx)
	w.wg.Go(func() {
		tick := time.NewTicker(watchEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				w.CheckReleases(ctx)
			}
		}
	})
}

// Stop 停下并等这一轮结束
func (w *Watcher) Stop() {
	if w.cancel != nil {
		w.cancel()
	}
	w.wg.Wait()
}

// CheckReleases 在线的集群各看一遍，互不等：一个集群的 Station 卡住时，别的照常（各集群查的是各自的 ClickHouse）
func (w *Watcher) CheckReleases(ctx context.Context) {
	agents, err := w.d.Clusters.ListAgents()
	if err != nil {
		watchLog.Warn("读在线的集群失败，下一轮再看", "err", err)
		return
	}
	var all sync.WaitGroup
	for _, a := range agents {
		if a.Status != agentmodel.StatusOnline {
			continue
		}
		all.Go(func() {
			round, done := context.WithTimeout(ctx, w.round)
			defer done()
			if err := w.checkCluster(round, a.ClusterID); err != nil && ctx.Err() == nil {
				watchLog.Warn("看发布之后有没有变差：这一轮没看完，之后接着", "cluster", a.ClusterID, "err", err)
			}
		})
	}
	all.Wait()
}

func (w *Watcher) checkCluster(ctx context.Context, clusterID string) error {
	snap, err := w.d.Clusters.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return err
	}
	tried := w.d.Now().UTC()
	now := tried // 发布的时刻、ClickHouse 里请求的时刻都是集群的钟：到没到时候按快照的时刻看
	if !snap.FetchedAt.IsZero() {
		now = snap.FetchedAt.UTC()
	}
	rows, err := w.d.Releases.List(ctx, database.ChangeEventQuery{ClusterID: clusterID, Since: now.Add(-FollowFor), Kinds: []string{changes.KindRollout}, Limit: maxFollowed})
	if err != nil {
		return err
	}
	stats := &windowStats{apm: w.d.APM, clusterID: clusterID, left: MaxQueriesPerRound, got: map[span][]apmRow{}, usual: sustained.NewUsualHours(clusterID, w.d.Hours)}
	if w.waiting(clusterID, tried) {
		stats.left = 0
	}
	var failed error
	for _, r := range followed(rows) {
		changed, err := r.advance(ctx, snap, stats, now)
		if err != nil && !errors.Is(err, errNoMoreQueries) {
			failed, stats.left = err, 0 // 这一轮不再查；不用查的（好了没有）照看
		}
		if !changed {
			continue
		}
		check, err := json.Marshal(r.check)
		if err == nil {
			err = w.d.Releases.SetReleaseCheck(context.WithoutCancel(ctx), r.ids, string(check)) // 到时限了，算好的照样写回
		}
		if err != nil {
			return err
		}
	}
	w.noteResult(clusterID, tried, failed, stats.asked > 0)
	return failed
}

// waiting 刚查失败过，还没到再试的时候
func (w *Watcher) waiting(clusterID string, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return now.Before(w.retry[clusterID].until)
}

// noteResult 查失败了隔一会儿再试，一次比一次隔得久；查成了从头算
func (w *Watcher) noteResult(clusterID string, now time.Time, failed error, asked bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case failed != nil:
		after := min(max(2*w.retry[clusterID].after, watchEvery), maxRetryAfter)
		w.retry[clusterID] = retryState{after: after, until: now.Add(after)}
	case asked:
		delete(w.retry, clusterID)
	}
}
