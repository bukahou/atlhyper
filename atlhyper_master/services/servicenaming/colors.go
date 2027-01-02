package servicenaming

import (
	"context"
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	"AtlHyper/model/cluster"
)

var log = logger.Module("ServiceIdentity")

const (
	// Palette 一个应用里最多几种颜色（色值在页面的样式里）
	Palette = 7
	// forgetAfter 这么久没见过的服务让出颜色
	forgetAfter = 30 * 24 * time.Hour
	// seenStep 最近一次见到往后挪不到这么多时不写库
	seenStep = 24 * time.Hour
	// writeTimeout 收快照的路上写库最多等多久；没写成的下一份快照再写
	writeTimeout = 5 * time.Second
)

// ColorStore 记下的颜色存在哪里
type ColorStore interface {
	List(ctx context.Context) ([]database.ServiceColor, error)
	Upsert(ctx context.Context, rows []database.ServiceColor) error
	Delete(ctx context.Context, rows []database.ServiceColor) error
}

// Colors 每个服务是第几种颜色：第一次见到时取空着的号，之后不变
type Colors struct {
	store ColorStore
	now   func() time.Time

	mu     sync.Mutex
	loaded bool
	// known 集群 → 名下的颜色
	known map[string]map[ColorKey]*colorEntry
}

type colorEntry struct {
	color    int
	lastSeen time.Time
	// storedSeen 库里那一行的最近一次见到；零值 = 还没写过
	storedSeen time.Time
}

// NewColors 创建；先 Load 再收快照
func NewColors(store ColorStore) *Colors {
	return &Colors{store: store, now: time.Now, known: map[string]map[ColorKey]*colorEntry{}}
}

// Load 从库里读回。没读回之前不分新的颜色：分了就会和库里记着的撞上
func (c *Colors) Load(ctx context.Context) error {
	rows, err := c.store.List(ctx)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loaded = true
	for _, r := range rows {
		c.cluster(r.ClusterID)[ColorKey{App: r.App, Service: r.Service}] = &colorEntry{color: r.Color, lastSeen: r.LastSeen, storedSeen: r.LastSeen}
	}
	return nil
}

func (c *Colors) cluster(id string) map[ColorKey]*colorEntry {
	if c.known[id] == nil {
		c.known[id] = map[ColorKey]*colorEntry{}
	}
	return c.known[id]
}

// Of 这个集群记下的颜色
func (c *Colors) Of(clusterID string) map[ColorKey]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[ColorKey]int, len(c.known[clusterID]))
	for k, e := range c.known[clusterID] {
		out[k] = e.color
	}
	return out
}

// EnrichSnapshot 每份快照看一眼有没有新的服务（满足 processor.SnapshotEnricher；不改快照）。
// 须排在补上「见过的服务」（servicememory.Memory）之后
func (c *Colors) EnrichSnapshot(clusterID string, snap *cluster.ClusterSnapshot) {
	seen := SeenIn(snap)
	if len(seen) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	if !c.isLoaded() {
		if err := c.Load(ctx); err != nil {
			log.Error("服务的颜色还没读回来，先都用灰的", "err", err)
			return
		}
	}
	write, forget := c.observe(clusterID, seen)
	if len(forget) > 0 {
		if err := c.store.Delete(ctx, forget); err != nil {
			log.Error("让出很久没见过的服务的颜色失败，读回时还在", "cluster", clusterID, "err", err)
		}
	}
	if len(write) == 0 {
		return
	}
	storable := Storable(write, "这个服务的颜色不存进库，重启之后可能换一种", func(r database.ServiceColor) Names {
		return Names{Cluster: r.ClusterID, Namespace: r.App, Service: r.Service}
	})
	if err := c.store.Upsert(ctx, storable); err != nil {
		log.Error("记服务的颜色失败，下一份快照再记", "cluster", clusterID, "rows", len(write), "err", err)
		return
	}
	c.written(clusterID, write)
}

func (c *Colors) isLoaded() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loaded
}

// observe 记下这一次见到的：新的取空着的号，忙的先取；一个请求数都没有的快照（刚启动）说不出谁忙，新的等下一份再分。
// 返回要写库的与要从库里删的
func (c *Colors) observe(clusterID string, seen []Seen) (write, forget []database.ServiceColor) {
	now := c.now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	known := c.cluster(clusterID)
	services := nameAll(seen) // 忙的在前（SeenIn）
	counted := slices.ContainsFunc(seen, func(s Seen) bool { return s.RPS > 0 })
	for _, n := range services {
		if e := known[n.colorKey()]; e != nil {
			e.lastSeen = now
		}
	}
	used := map[string]map[int]bool{}
	for k, e := range known {
		if now.Sub(e.lastSeen) > forgetAfter {
			delete(known, k)
			forget = append(forget, database.ServiceColor{ClusterID: clusterID, App: k.App, Service: k.Service})
			continue
		}
		take(used, k.App, e.color)
	}
	for _, n := range services {
		k := n.colorKey()
		if counted && known[k] == nil {
			known[k] = &colorEntry{color: freeColor(used[k.App]), lastSeen: now}
			take(used, k.App, known[k].color)
		}
	}
	for k, e := range known {
		if e.lastSeen.Sub(e.storedSeen) >= seenStep {
			write = append(write, database.ServiceColor{ClusterID: clusterID, App: k.App, Service: k.Service, Color: e.color, LastSeen: e.lastSeen})
		}
	}
	return write, forget
}

func take(used map[string]map[int]bool, app string, color int) {
	if used[app] == nil {
		used[app] = map[int]bool{}
	}
	used[app][color] = true
}

// freeColor 空着的最小的号；用完了是 0（灰）
func freeColor(used map[int]bool) int {
	for i := 1; i <= Palette; i++ {
		if !used[i] {
			return i
		}
	}
	return 0
}

func (c *Colors) written(clusterID string, rows []database.ServiceColor) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range rows {
		if e := c.known[clusterID][ColorKey{App: r.App, Service: r.Service}]; e != nil {
			e.storedSeen = r.LastSeen
		}
	}
}
