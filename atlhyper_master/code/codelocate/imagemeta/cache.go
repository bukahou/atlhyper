package imagemeta

import (
	"context"
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("ImageMeta")

// Store 读到的结果存哪（database.CodeLocateRepository 满足）
type Store interface {
	ListImageMeta(ctx context.Context) ([]database.ImageMeta, error)
	UpsertImageMeta(ctx context.Context, m database.ImageMeta) error
}

// Limits 读镜像仓库的上限
type Limits struct {
	// PerRound 每轮（ReadDue 一次）最多读几个摘要；Concurrency 同时读几个；CallTimeout 一个摘要的总时限
	PerRound    int
	Concurrency int
	CallTimeout time.Duration
	// MaxWanted 等着读的摘要最多记几个（超出的下一轮再记）
	MaxWanted int
}

// DefaultLimits 默认上限：每分钟一轮时，新摘要几十个也在几分钟里读完；Docker Hub 匿名额度按每个摘要读一次算够用
var DefaultLimits = Limits{PerRound: 10, Concurrency: 2, CallTimeout: 30 * time.Second, MaxWanted: 1000}

// 退避：读失败的按次数加长；要凭据、没有这个摘要的一天后再试；读到了（含没有标注、认不出的清单）不再读
const (
	failedBackoffBase = 5 * time.Minute
	failedBackoffMax  = 6 * time.Hour
	missingBackoff    = 24 * time.Hour
)

type key struct{ digest, platform string }

type wanted struct {
	repository string
	platform   Platform
}

// Stats 启动以来读了几次、各种结果几次（日志与验收用）
type Stats struct {
	Reads    int
	ByStatus map[string]int
}

// Cache 按摘要的结果：请求里只查（Lookup，⛔ 不发请求），后台按 Want 记下的读（ReadDue）
type Cache struct {
	fetcher Fetcher
	store   Store
	limits  Limits
	now     func() time.Time

	mu     sync.Mutex
	rows   map[key]Meta
	wanted map[key]wanted
	stats  Stats
}

// NewImageMetaCache 创建；用之前先 Load
func NewImageMetaCache(f Fetcher, s Store, l Limits) *Cache {
	return &Cache{fetcher: f, store: s, limits: l, now: time.Now, rows: map[key]Meta{}, wanted: map[key]wanted{},
		stats: Stats{ByStatus: map[string]int{}}}
}

// Load 从库里读回已有的结果
func (c *Cache) Load(ctx context.Context) error {
	rows, err := c.store.ListImageMeta(ctx)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range rows {
		c.rows[key{r.Digest, r.Platform}] = fromRow(r)
	}
	return nil
}

// Lookup 这个摘要在这个平台上读到的结果：先按多架构索引的平台找，再按单架构找；没读过为 false
func (c *Cache) Lookup(digest string, p Platform) (Meta, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lookupLocked(digest, p)
}

func (c *Cache) lookupLocked(digest string, p Platform) (Meta, bool) {
	if m, ok := c.rows[key{digest, p.IndexKey()}]; ok {
		return m, true
	}
	m, ok := c.rows[key{digest, ""}]
	return m, ok
}

// Want 记下要读：没读过、或上次失败且退避已过时才记；仓库或摘要为空的不记
func (c *Cache) Want(repository, digest string, p Platform) {
	if repository == "" || digest == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if m, ok := c.lookupLocked(digest, p); ok && !c.dueLocked(m) {
		return
	}
	k := key{digest, p.IndexKey()}
	if _, ok := c.wanted[k]; !ok && len(c.wanted) >= c.limits.MaxWanted {
		return
	}
	c.wanted[k] = wanted{repository: repository, platform: p}
}

// dueLocked 这个结果到了该重读的时候
func (c *Cache) dueLocked(m Meta) bool {
	var wait time.Duration
	switch m.Status {
	case StatusOK, StatusNoAnnotation, StatusUnsupported:
		return false
	case StatusUnauthorized, StatusNotFound:
		wait = missingBackoff
	default:
		wait = failedBackoffBase
		for i := 1; i < m.Attempts && wait < failedBackoffMax; i++ {
			wait *= 2
		}
		wait = min(wait, failedBackoffMax)
	}
	return !c.now().Before(m.FetchedAt.Add(wait))
}

// ReadDue 读一批记下的（最多 PerRound 个、同时 Concurrency 个，每个有总时限），结果写库与内存；返回读了几个
func (c *Cache) ReadDue(ctx context.Context) int {
	c.mu.Lock()
	keys := make([]key, 0, len(c.wanted))
	for k := range c.wanted {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].digest+keys[i].platform < keys[j].digest+keys[j].platform })
	if len(keys) > c.limits.PerRound {
		keys = keys[:c.limits.PerRound]
	}
	batch := make(map[key]wanted, len(keys))
	for _, k := range keys {
		batch[k] = c.wanted[k]
		delete(c.wanted, k)
	}
	c.mu.Unlock()
	if len(batch) == 0 {
		return 0
	}

	sem := make(chan struct{}, max(1, c.limits.Concurrency))
	var wg sync.WaitGroup
	results := make(chan Meta, len(batch))
	for k, w := range batch {
		wg.Add(1)
		go func(k key, w wanted) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			callCtx, cancel := context.WithTimeout(ctx, c.limits.CallTimeout)
			defer cancel()
			results <- c.fetcher.FetchImageMeta(callCtx, w.repository, k.digest, w.platform)
		}(k, w)
	}
	wg.Wait()
	close(results)

	counts := map[string]int{}
	n := 0
	for m := range results {
		n++
		c.mu.Lock()
		if m.Status == StatusFailed || m.Status == StatusUnauthorized || m.Status == StatusNotFound {
			if prev, ok := c.rows[key{m.Digest, m.Platform}]; ok {
				m.Attempts = prev.Attempts
			}
			m.Attempts++
		} else {
			m.Attempts = 0
		}
		c.rows[key{m.Digest, m.Platform}] = m
		c.stats.Reads++
		c.stats.ByStatus[m.Status]++
		c.mu.Unlock()
		counts[m.Status]++
		if err := c.store.UpsertImageMeta(ctx, toRow(m)); err != nil {
			log.Warn("镜像标注写库失败（内存里已有，重启后会重读）", "digest", m.Digest, "err", err)
		}
	}
	log.Info("读了镜像标注", "digests", n, "byStatus", counts, "waiting", c.waiting())
	return n
}

func (c *Cache) waiting() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.wanted)
}

// Stats 见 Stats
func (c *Cache) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	by := make(map[string]int, len(c.stats.ByStatus))
	for k, v := range c.stats.ByStatus {
		by[k] = v
	}
	return Stats{Reads: c.stats.Reads, ByStatus: by}
}

func fromRow(r database.ImageMeta) Meta {
	return Meta{Digest: r.Digest, Platform: r.Platform, Repository: r.Repository, Source: r.Source, Revision: r.Revision,
		SourceFrom: r.SourceFrom, RevisionFrom: r.RevisionFrom, Status: r.Status, Attempts: r.Attempts, FetchedAt: r.FetchedAt}
}

func toRow(m Meta) database.ImageMeta {
	return database.ImageMeta{Digest: m.Digest, Platform: m.Platform, Repository: m.Repository, Source: m.Source, Revision: m.Revision,
		SourceFrom: m.SourceFrom, RevisionFrom: m.RevisionFrom, Status: m.Status, Attempts: m.Attempts, FetchedAt: m.FetchedAt.UTC()}
}
