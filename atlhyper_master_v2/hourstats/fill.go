// fill.go 后台把已经过去的小时备好。
//
// ClickHouse 常由几套环境共用，备数据不能和页面抢：同一时间只有一条、每条最多三小时；做完歇四倍于它用掉的时间
// （最多占一个空位的五分之一）；有人在等查询时先让着；到了 Agent 那边也排在有人等的后面、少用几个核。
// 主控启动后等一会儿才开始，从最近的往前补，刚装上时 7 天约要十几分钟备齐，这期间长时间范围照旧整段现查。

package hourstats

import (
	"context"
	"sync"
	"time"

	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	logmodel "AtlHyper/model_v3/log"
)

const (
	// Keep 存多久（比最长的时间范围多一天）
	Keep = maxWindow + 24*time.Hour
	// startDelay 启动后等多久才开始备：先让页面与各处的第一轮跑完
	startDelay = time.Minute
	// settleDelay 一个小时过去多久才算定下来：等采集器把最后一批送到
	settleDelay = 10 * time.Minute
	// checkEvery 隔多久按个数核对一遍存着的小时（晚到的数据、过了 ClickHouse 保留期的）
	checkEvery = time.Hour
	// fillChunk 一条最多备几个小时
	fillChunk = 3
	// fillTimeout 一条最多等多久
	fillTimeout = time.Minute
	// restFactor 做完歇几倍于它用掉的时间；minRest / idleRest 至少歇多久、没有要备的时隔多久再看
	restFactor = 4
	minRest    = 5 * time.Second
	idleRest   = time.Minute
	// maxYield 有人在等查询时最多让多久
	maxYield = 30 * time.Second
	// maxBackoff 一个集群一直备不成时最多隔多久再试
	maxBackoff = 30 * time.Minute
)

// signal 一类数据：用哪个指令查、存成哪几份、数个数的那份叫什么
type signal struct {
	action string
	parts  []string
	counts string
}

var signals = []signal{
	{command.ActionQueryTraces, traceParts, apm.HourPartCounts},
	{command.ActionQueryLogs, []string{partLogs}, logmodel.HourPartCounts},
}

// filler 后台那一个循环的状态（只有它自己用，不加锁；stop 除外）
type filler struct {
	clusters map[string]*clusterFill
	stop     context.CancelFunc
	done     chan struct{}
	once     sync.Once
}

func newFiller() filler {
	return filler{clusters: map[string]*clusterFill{}, done: make(chan struct{})}
}

// clusterFill 一个集群备到哪了
type clusterFill struct {
	checked map[string]*check // 指令 → 最近一次核对
	retryAt time.Time
	backoff time.Duration
	single  bool // 一次几小时时行数到过上限：改成一小时一条
}

// check 按个数核对的结果
type check struct {
	at    time.Time
	until time.Time      // 核对到哪个整点为止
	need  map[int64]bool // 要（重新）算的整点
	skip  map[int64]bool // 一个小时的行数就到了上限，合不了
	ready bool           // 备齐过（只记一次日志）
}

// Start 读回存着哪些，开始后台备数据
func (s *Service) Start(ctx context.Context) {
	if err := s.load(ctx); err != nil {
		log.Warn("读按小时的统计失败，会重新备", "err", err)
	}
	ctx, s.fill.stop = context.WithCancel(ctx)
	go func() {
		defer close(s.fill.done)
		if !sleep(ctx, startDelay) {
			return
		}
		for {
			if !sleep(ctx, s.fillOnce(ctx)) {
				return
			}
		}
	}()
}

// Stop 停下后台，等手上那一条结束
func (s *Service) Stop() {
	s.fill.once.Do(func() {
		if s.fill.stop != nil {
			s.fill.stop()
			<-s.fill.done
		}
	})
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// fillOnce 各在线集群最多各做一条，返回之后该歇多久
func (s *Service) fillOnce(ctx context.Context) time.Duration {
	agents, err := s.agents.ListAgents()
	if err != nil {
		return idleRest
	}
	var spent time.Duration
	worked := false
	for _, a := range agents {
		if a.Status != agentmodel.StatusOnline {
			continue
		}
		if s.yield(ctx); ctx.Err() != nil {
			return 0
		}
		started := time.Now()
		if s.fillCluster(ctx, a.ClusterID) {
			worked = true
			spent += time.Since(started)
		}
	}
	if !worked {
		return idleRest
	}
	return max(minRest, restFactor*spent)
}

// yield 有人在等查询时让一会儿
func (s *Service) yield(ctx context.Context) {
	for waited := time.Duration(0); s.asking.Load() > 0 && waited < maxYield; waited += time.Second {
		if !sleep(ctx, time.Second) {
			return
		}
	}
}

// fillCluster 给一个集群做一条（核对个数，或备几个小时）；没有要做的、还没到重试的时候为假
func (s *Service) fillCluster(ctx context.Context, clusterID string) bool {
	now := s.now()
	c := s.fill.clusters[clusterID]
	if c == nil {
		c = &clusterFill{checked: map[string]*check{}}
		s.fill.clusters[clusterID] = c
	}
	if now.Before(c.retryAt) || !s.supports(clusterID) {
		return false
	}
	settled := now.Add(-settleDelay).Truncate(time.Hour)
	for _, sig := range signals {
		done := c.checked[sig.action]
		var err error
		switch {
		case done == nil || now.Sub(done.at) >= checkEvery:
			err = s.check(ctx, clusterID, sig, c, now, settled)
		default:
			hours := done.next(settled, c.chunk())
			if len(hours) == 0 {
				if !done.ready {
					done.ready = true
					log.Info("按小时的统计备齐了", "cluster", clusterID, "query", sig.action)
				}
				continue
			}
			err = s.fillHours(ctx, clusterID, sig, c, done, hours)
		}
		if err != nil {
			s.backOff(clusterID, sig, c, now, err)
		} else {
			c.backoff = 0
		}
		return true
	}
	return false
}

func (c *clusterFill) chunk() int {
	if c.single {
		return 1
	}
	return fillChunk
}

func (s *Service) backOff(clusterID string, sig signal, c *clusterFill, now time.Time, err error) {
	c.backoff = min(max(time.Minute, 2*c.backoff), maxBackoff)
	c.retryAt = now.Add(c.backoff)
	log.Warn("备按小时的统计失败，过一会儿再试", "cluster", clusterID, "query", sig.action, "after", c.backoff.String(), "err", err)
}
