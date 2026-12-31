// Package middlewaretroubles 自带检测「数据库、缓存出问题」：一套 TiDB、Redis 要不要说。好坏在 middlewarehealth 一处判，这里只看
// 连着多久了、是不是一直就这样。一直就这样的（只有一个存储节点、副本数却没有改成 1，会一直少副本）只在页面上说，变坏了才提醒
package middlewaretroubles

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/alertcond"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/middleware"
)

var log = logger.Module("MiddlewareTroubles")

const (
	// reportOld Station 每分钟看一遍，这么久没有新的就不判
	reportOld = 5 * time.Minute
	// goneAfter 一套不见了满这么久才算集群里没有它了：单个的 Pod 重建时会不见一会儿
	goneAfter = 5 * time.Minute
	// learnAtMost 头一次看见一套时，等它的数到齐，最多等这么久
	learnAtMost = 10 * time.Minute
	// settingPrefix 设置表里记着每一套的键：前缀、集群、编号
	settingPrefix = "middleware.watch/"
	storeTimeout  = 5 * time.Second
)

// Clusters 各集群在不在线（datahub.Store 满足）
type Clusters interface {
	ListAgents() ([]agentmodel.AgentInfo, error)
}

// Snapshots 各集群最近的快照（datahub.Store 满足）
type Snapshots interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// Store 记着每一套说过什么、一直就这样的是哪几样：主控重启之后接着用（database.SettingsRepository 满足）
type Store interface {
	GetByPrefix(ctx context.Context, prefix string) ([]*database.Setting, error)
	Set(ctx context.Context, setting *database.Setting) error
	Delete(ctx context.Context, key string) error
}

// Watcher 只由告警条件那一个循环用，不加锁
type Watcher struct {
	clusters Clusters
	snaps    Snapshots
	store    Store
	now      func() time.Time
	records  map[systemKey]*record // nil = 还没有从库里读出来
}

// NewWatcher 建 Watcher；库里记着的在头一轮读
func NewWatcher(clusters Clusters, snaps Snapshots, store Store) *Watcher {
	return &Watcher{clusters: clusters, snaps: snaps, store: store, now: time.Now}
}

type systemKey struct{ clusterID, id string }

func (k systemKey) setting() string { return settingPrefix + k.clusterID + "/" + k.id }

// round 一轮里看到的（alertcond.MachineTroubles）
type round struct {
	all  []aiops.MachineTrouble
	seen map[string]*middleware.Report // 这一轮说得出怎样的集群
	w    *Watcher
	// blind 在说的那几样里，有这一轮读不到数的
	blind map[systemKey]bool
}

// MiddlewareTroubles 见 alertcond.MiddlewareSource
func (w *Watcher) MiddlewareTroubles() alertcond.MachineTroubles {
	r := &round{seen: map[string]*middleware.Report{}, blind: map[systemKey]bool{}, w: w}
	if err := w.load(); err != nil {
		log.Warn("读各套数据库、缓存说过什么失败，这一轮不判", "err", err)
		return r
	}
	agents, err := w.clusters.ListAgents()
	if err != nil {
		log.Warn("读集群列表失败，这一轮不判数据库、缓存", "err", err)
		return r
	}
	for _, a := range agents {
		if a.ClusterID == "" || a.Status == agentmodel.StatusOffline || r.seen[a.ClusterID] != nil {
			continue
		}
		snap, err := w.snaps.GetSnapshot(a.ClusterID)
		if err != nil || snap == nil || snap.Middleware == nil || w.now().Sub(snap.Middleware.CheckedAt) > reportOld {
			continue
		}
		r.seen[a.ClusterID] = snap.Middleware
		if snap.Middleware.Collecting {
			w.look(r, a.ClusterID, snap.Middleware)
		}
	}
	return r
}

func (w *Watcher) look(r *round, clusterID string, report *middleware.Report) {
	present := map[string]bool{}
	for i := range report.Systems {
		src := &report.Systems[i]
		key := systemKey{clusterID, src.ID}
		present[src.ID] = true
		rec := w.records[key]
		if rec == nil {
			rec = &record{}
			w.records[key] = rec
		}
		facts := factsOf(src, rec.told("unreachable"))
		r.blind[key] = rec.note(src, facts, w.now())
		w.save(key, rec)
		if t := rec.trouble(key, facts); t != nil {
			r.all = append(r.all, *t)
		}
	}
	for key, rec := range w.records {
		if key.clusterID != clusterID || present[key.id] {
			continue
		}
		if rec.missing.IsZero() {
			rec.missing = w.now()
		}
		if w.now().Sub(rec.missing) >= goneAfter {
			w.forget(key)
		}
	}
}

func (r *round) All() []aiops.MachineTrouble { return r.all }

// Over 见 alertcond.MachineTroubles
func (r *round) Over(_, clusterID, target string) (over string, known bool) {
	report := r.seen[clusterID]
	key := systemKey{clusterID, target}
	switch {
	case report == nil:
		return "", false
	case !report.Collecting:
		return aiops.ItemOverQuiet, true
	}
	for i := range report.Systems {
		if report.Systems[i].ID == target {
			return "", !r.blind[key]
		}
	}
	if r.w.records[key] != nil { // 刚不见
		return "", false
	}
	return aiops.ItemOverGone, true
}

func (w *Watcher) load() error {
	if w.records != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	rows, err := w.store.GetByPrefix(ctx, settingPrefix)
	if err != nil {
		return err
	}
	records := map[systemKey]*record{}
	for _, row := range rows {
		clusterID, id, ok := strings.Cut(strings.TrimPrefix(row.Key, settingPrefix), "/")
		rec := &record{saved: row.Value}
		if err := json.Unmarshal([]byte(row.Value), rec); err != nil || !ok {
			log.Warn("一套数据库、缓存说过什么读不懂，当作头一次看见它", "key", row.Key, "err", err)
			continue
		}
		records[systemKey{clusterID, id}] = rec
	}
	w.records = records
	return nil
}

// save 有变化才写；没有写成的下一轮再写
func (w *Watcher) save(key systemKey, rec *record) {
	raw, err := json.Marshal(rec)
	if err != nil || string(raw) == rec.saved {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := w.store.Set(ctx, &database.Setting{Key: key.setting(), Value: string(raw), Description: "数据库、缓存的提醒说过什么", UpdatedAt: w.now()}); err != nil {
		log.Warn("记一套数据库、缓存说过什么失败，下一轮再记", "system", key.id, "err", err)
		return
	}
	rec.saved = string(raw)
}

func (w *Watcher) forget(key systemKey) {
	ctx, cancel := context.WithTimeout(context.Background(), storeTimeout)
	defer cancel()
	if err := w.store.Delete(ctx, key.setting()); err != nil {
		log.Warn("删掉一套已经不在的数据库、缓存的记录失败，下一轮再删", "system", key.id, "err", err)
		return
	}
	delete(w.records, key)
}

func (rec *record) trouble(key systemKey, facts []aiops.MiddlewareFact) *aiops.MachineTrouble {
	t := &aiops.MachineTrouble{Detector: aiops.DetectorMiddlewareTrouble, ClusterID: key.clusterID, Target: key.id, Kind: aiops.EntityMiddleware,
		Severity: severity.Medium, Middleware: aiops.NewMiddlewareTrouble(key.id)}
	for _, f := range facts {
		since, crit := rec.saying(f)
		if since.IsZero() {
			continue
		}
		if f.Tone = string(model.ToneWarn); crit {
			f.Tone, t.Severity = string(model.ToneCrit), severity.High
		}
		if t.Since.IsZero() || since.Before(t.Since) {
			t.Since = since
		}
		t.Middleware.Findings = append(t.Middleware.Findings, f)
	}
	t.Value = len(t.Middleware.Findings)
	if t.Value == 0 {
		return nil
	}
	return t
}

var _ alertcond.MiddlewareSource = (*Watcher)(nil)
