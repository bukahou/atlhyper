package middleware

import (
	"cmp"
	"context"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/middleware"
)

const (
	// lookEvery 多久看一遍，与采集器收一次的间隔一样
	lookEvery   = time.Minute
	lookSoon    = 15 * time.Second // 有刚换了账号、在等第一个数的
	lookTimeout = 30 * time.Second
	// freshWithin 最后一个数早于这么久，不再算是「现在」
	freshWithin = 3 * time.Minute
	// askAtOnce 同时问几个 Redis
	askAtOnce = 8
	// usualEvery 平时是多少隔多久再查一次
	usualEvery = time.Hour
)

// Watcher 每分钟看一遍，结果随快照上报。另起一路看，不拖住快照
type Watcher struct {
	numbers    repository.MiddlewareRepository
	redis      repository.RedisInfoRepository
	databases  repository.DatabaseStatusRepository
	collecting bool
	now        func() time.Time

	mu       sync.Mutex
	latest   *middleware.Report
	busy     bool
	lookedAt time.Time
	every    time.Duration
	stamp    time.Time // 上一次看的时候账号的目录是哪一份

	// 只有看的那一路用，不用锁
	accounts *accountBook
	lastSeen map[middleware.PodRef]time.Time
	behind   map[middleware.PodRef]time.Time // 从什么时候起一直落后得多
	usual    map[middleware.PodRef]middleware.Usual
	usualAt  time.Time
}

// NewWatcher collecting 是采集器收不收中间件的指标。关着时只认，不去连任何一个；numbers 为 nil 是没有接存监控数据的库
func NewWatcher(numbers repository.MiddlewareRepository, redis repository.RedisInfoRepository, databases repository.DatabaseStatusRepository, accounts AccountsAt, collecting bool) *Watcher {
	return &Watcher{numbers: numbers, redis: redis, databases: databases, accounts: openAccounts(accounts), collecting: collecting, now: time.Now, every: lookEvery}
}

// Latest 最近一次看到的；还没有看过时是 nil
func (w *Watcher) Latest() *middleware.Report {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.latest
}

// Observe 到时候了、账号换了，就按这一批 Pod 再看一遍，不等它看完
func (w *Watcher) Observe(pods []cluster.Pod) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now, stamp := w.now(), w.accounts.stamp()
	if w.busy || now.Sub(w.lookedAt) < w.every && stamp.Equal(w.stamp) {
		return
	}
	w.busy, w.lookedAt, w.stamp = true, now, stamp
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), lookTimeout)
		defer cancel()
		report := w.Look(ctx, pods)
		w.mu.Lock()
		defer w.mu.Unlock()
		w.latest, w.busy, w.every = report, false, lookEvery
		if slices.ContainsFunc(report.Systems, func(s middleware.System) bool {
			return slices.ContainsFunc(s.Instances, func(i middleware.Instance) bool { return i.State == middleware.StateAccountPending })
		}) {
			w.every = lookSoon
		}
	}()
}

// Look 看一遍
func (w *Watcher) Look(ctx context.Context, pods []cluster.Pod) *middleware.Report {
	all := find(pods)
	w.accounts.read(w.now())
	for _, one := range all {
		one.account = w.accounts.of(one)
	}
	var samples map[middleware.PodRef][]middleware.Sample
	var queryFailed bool
	if w.collecting && slices.ContainsFunc(all, func(one *found) bool { return one.address != "" }) {
		w.ask(ctx, all)
		var err error
		if samples, err = w.numbers.RecentSamples(ctx); err != nil {
			queryFailed = true
			logger.Warn("中间件的指标没有查成", "err", err)
		}
	}
	now := w.now()
	for _, one := range all {
		one.read(samples[one.pod], now)
		if one.State == "" {
			one.State = w.stateOf(one, samples[one.pod], queryFailed, now)
		}
		if slices.Contains(statesAboutAccount, one.State) {
			one.AccountKey = keyOf(one)
		}
		if one.State == middleware.StateAccountInvalid {
			one.AccountProblem = one.account.Problem
		}
	}
	w.remember(all)
	w.timeBehind(all, now)
	w.compareEvicted(ctx, all, now)
	report := &middleware.Report{CheckedAt: now.UTC(), Collecting: w.collecting, Systems: []middleware.System{}, Accounts: w.accounts.place(all)}
	for _, members := range grouped(all) {
		report.Systems = append(report.Systems, systemOf(members, samples, now))
	}
	slices.SortFunc(report.Systems, func(a, b middleware.System) int { return cmp.Compare(a.ID, b.ID) })
	w.readCalls(ctx, report)
	return report
}

// remember 查询只回看十分钟：断了更久的，最后一次收到数是什么时候由这里记着，说得出它原来是连得上的
func (w *Watcher) remember(all []*found) {
	seen := map[middleware.PodRef]time.Time{}
	for _, one := range all {
		if one.Role == middleware.RoleSentinel {
			continue
		}
		if one.LastSeenAt != nil {
			seen[one.pod] = *one.LastSeenAt
		} else if at, ok := w.lastSeen[one.pod]; ok {
			one.LastSeenAt, seen[one.pod] = &at, at
		}
	}
	w.lastSeen = seen
}

// timeBehind 落后得多的连着多久了。中间有一次跟上了、问不到，就从头算
func (w *Watcher) timeBehind(all []*found, now time.Time) {
	behind := map[middleware.PodRef]time.Time{}
	for _, one := range all {
		if one.Database == nil || one.Database.Replication == nil {
			continue
		}
		rep := one.Database.Replication
		if rep.LagSeconds == nil || *rep.LagSeconds < middleware.BehindSeconds {
			continue
		}
		since, waiting := w.behind[one.pod]
		if !waiting {
			since = now
		}
		behind[one.pod] = since
		lasted := int64(now.Sub(since) / time.Second)
		rep.BehindFor = &lasted
	}
	w.behind = behind
}

// compareEvicted 有淘汰得不少的才去查平时是多少，一小时最多一次
func (w *Watcher) compareEvicted(ctx context.Context, all []*found, now time.Time) {
	busy := slices.DeleteFunc(slices.Clone(all), func(one *found) bool {
		return one.Redis == nil || one.Redis.EvictedPerMinute == nil || *one.Redis.EvictedPerMinute < middleware.AskUsualFrom
	})
	if len(busy) == 0 {
		return
	}
	if w.usualAt.IsZero() || now.Sub(w.usualAt) >= usualEvery {
		w.usualAt = now
		usual, err := w.numbers.UsualEvicted(ctx)
		if err != nil {
			logger.Warn("平时淘汰多少没有查成，这一小时不比", "err", err)
		}
		w.usual = usual
	}
	for _, one := range busy {
		if usual, ok := w.usual[one.pod]; ok {
			one.Redis.EvictedUsual = &usual
		}
	}
}

// readCalls 各服务连了哪几处来自链路，与采集开没开无关
func (w *Watcher) readCalls(ctx context.Context, report *middleware.Report) {
	if w.numbers == nil {
		return
	}
	at := w.now().UTC()
	calls, err := w.numbers.RecentCalls(ctx)
	if err != nil {
		logger.Warn("各服务连了哪几处数据库没有查成", "err", err)
		return
	}
	report.Calls, report.CallsAt = calls, &at
}

func (w *Watcher) ask(ctx context.Context, all []*found) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, askAtOnce)
	for _, one := range all {
		if one.address == "" || one.account != nil && one.account.Problem != "" {
			continue
		}
		var question func()
		switch {
		case one.kind == middleware.KindRedis:
			question = func() { one.answer = w.askRedis(ctx, one) }
		case one.isDatabase() && one.account != nil: // 没有账号的不去连：连上又不登录，MySQL 会记成捣乱的，攒多了把这个地址拦掉
			question = func() {
				answer := w.databases.AskDatabase(ctx, one.address, *one.account)
				one.said = &answer
			}
		default:
			continue
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			question()
		})
	}
	wg.Wait()
}

// askRedis 哨兵多半没有设密码，先不带着问；Redis 与采集器一样，给了就带着
func (w *Watcher) askRedis(ctx context.Context, one *found) *middleware.RedisAnswer {
	account := one.account
	if one.Role == middleware.RoleSentinel {
		account = nil
	}
	answer := w.redis.AskRedis(ctx, one.address, account)
	if answer.State == middleware.StateNeedsPassword && account == nil && one.account != nil {
		answer = w.redis.AskRedis(ctx, one.address, one.account)
	}
	return &answer
}

// stateOf 在跑、有地址的那些现在怎样。先看它自己答了什么，再看收没收到数
func (w *Watcher) stateOf(one *found, samples []middleware.Sample, queryFailed bool, now time.Time) string {
	switch {
	case one.isDatabase() && one.account == nil:
		return middleware.StateNeedsAccount
	case !w.collecting:
		return middleware.StateNotCollected
	case one.account != nil && one.account.Problem != "":
		return middleware.StateAccountInvalid
	case one.said != nil && one.said.State != middleware.StateOK:
		return one.said.State
	case one.answer != nil && one.answer.State != middleware.StateOK:
		return one.answer.State
	case one.Role == middleware.RoleSentinel:
		return middleware.StateOK // 哨兵没有要收的数，答了就是好的
	case queryFailed:
		return middleware.StateUnknown
	}
	if up := latest(samples, middleware.MetricUp, ""); up != nil && now.Sub(up.At) <= freshWithin && up.Last == 0 {
		return middleware.StateUnreachable
	}
	if one.LastSeenAt == nil || now.Sub(*one.LastSeenAt) > freshWithin {
		if one.account != nil {
			return w.accounts.withoutNumbers(one.account, now)
		}
		return middleware.StateNoData
	}
	return middleware.StateOK
}
