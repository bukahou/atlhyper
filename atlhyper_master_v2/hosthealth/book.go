// Package hosthealth 每块盘自己记着的健康、软 RAID、ZFS、内存纠错：好坏只在这里判，页面、清单、首页与提醒都用它。
// 每样东西记一笔（capacity_results 那张表，一样一行）：寿命哪天变了一格、读不出的扇区从几个变到几个、从第一次看见就这样的是哪几样。
// ClickHouse 只留 7 天，寿命一格是 1%，多半几个月才变一次。
//
// ⛔ 在睡的盘每十分钟照送旧数：算变化一律看盘真的被读的那一刻（metrics.DiskHealth.ReadAt）
package hosthealth

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

var log = logger.Module("HostHealth")

const (
	resultKind   = "host_health" // capacity_results.kind
	lookEvery    = time.Minute
	readingOld   = 5 * time.Minute // 监控数据的那一头断了时，快照里一直是同一份旧的
	forgetAfter  = 7 * 24 * time.Hour
	storeTimeout = 5 * time.Second
	memoryItem   = "memory"
	poolPrefix   = "zfs:"
)

// Snapshots 各集群与它们最近的快照（datahub.Store 满足）
type Snapshots interface {
	ListAgents() ([]agentmodel.AgentInfo, error)
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// itemKey 哪台上的哪样东西。name 是第一次看见时的名字，盘改了名字也不变
type itemKey struct{ clusterID, host, name string }

func (k itemKey) row() string { return k.host + "/" + k.name }

// Book 各样东西的记录
type Book struct {
	snaps Snapshots
	store database.CapacityResultRepository
	now   func() time.Time

	mu      sync.Mutex
	records map[itemKey]*record
	loaded  map[string]bool // 库里的读出来了的集群

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewBook 建 Book；Start 之后每分钟看一遍
func NewBook(snaps Snapshots, store database.CapacityResultRepository) *Book {
	return &Book{snaps: snaps, store: store, now: time.Now, records: map[itemKey]*record{}, loaded: map[string]bool{}}
}

// Start 开始看
func (b *Book) Start() {
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	b.wg.Go(func() {
		tick := time.NewTicker(lookEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				b.look(ctx)
			}
		}
	})
}

// Stop 停下，等这一遍看完
func (b *Book) Stop() {
	if b.cancel != nil {
		b.cancel()
	}
	b.wg.Wait()
}

func (b *Book) look(ctx context.Context) {
	agents, err := b.snaps.ListAgents()
	if err != nil {
		log.Warn("读集群列表失败，这一遍不看盘的健康", "err", err)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, a := range agents {
		if a.ClusterID == "" || a.Status == agentmodel.StatusOffline {
			continue
		}
		snap, err := b.snaps.GetSnapshot(a.ClusterID)
		if err != nil || snap == nil || snap.OTel == nil {
			continue
		}
		if err := b.load(ctx, a.ClusterID); err != nil {
			log.Warn("读盘的健康的记录失败，这一遍不看", "cluster", a.ClusterID, "err", err)
			continue
		}
		for _, list := range [][]metrics.NodeMetrics{snap.OTel.MetricsNodes, snap.OTel.Machines} {
			for i := range list {
				if nm := &list[i]; nm.Health != nil && (nm.Timestamp.IsZero() || b.now().Sub(nm.Timestamp) <= readingOld) {
					b.lookHost(ctx, a.ClusterID, nm)
				}
			}
		}
	}
}

func (b *Book) lookHost(ctx context.Context, clusterID string, nm *metrics.NodeMetrics) {
	h, now := nm.Health, b.now()
	present := map[string]bool{}
	note := func(name string, part model.HealthPart, write func(r *record)) {
		key := itemKey{clusterID, nm.NodeName, name}
		r := b.records[key]
		if r == nil {
			r = &record{Part: part}
			b.records[key] = r
		}
		present[name], r.missing = true, time.Time{}
		write(r)
		b.save(ctx, key, r)
	}
	for i, name := range b.namesOf(clusterID, nm.NodeName, h.Disks) {
		d := &h.Disks[i]
		if d.ReadAt == nil && b.records[itemKey{clusterID, nm.NodeName, name}] == nil {
			continue // 从来没有读到过，没有什么可记
		}
		note(name, model.HealthPartDisk, func(r *record) {
			r.Model, r.Size = d.Model, d.SizeBytes
			r.noteDisk(d)
		})
	}
	for i := range h.Arrays {
		note(h.Arrays[i].Name, model.HealthPartArray, func(r *record) { r.note(arrayFacts(&h.Arrays[i]), now) })
	}
	for i := range h.Pools {
		note(poolPrefix+h.Pools[i].Name, model.HealthPartPool, func(r *record) { r.note(poolFacts(&h.Pools[i]), now) })
	}
	if h.Memory != nil {
		note(memoryItem, model.HealthPartMemory, func(r *record) { r.noteMemory(h.Memory, now) })
	}
	for key, r := range b.records {
		readable := !h.RestUnread
		if r.Part == model.HealthPartDisk {
			readable = h.Reader == metrics.DiskReaderOK
		}
		if key.clusterID != clusterID || key.host != nm.NodeName || present[key.name] || !readable {
			continue
		}
		if r.missing.IsZero() {
			r.missing = now
		}
		if now.Sub(r.missing) >= forgetAfter {
			b.forget(ctx, key)
		}
	}
}

// namesOf 这几块盘各是记录里的哪一块。没有序列号可认：型号与大小一样的几块里，开机小时数、写入量只会变大，
// 名字对得上就照名字；有一块对不上（重启之后 sda、sdb 对调了），整组按最接近的认。都不像的是新的一块
func (b *Book) namesOf(clusterID, host string, disks []metrics.DiskHealth) []string {
	out := make([]string, len(disks))
	taken := map[string]bool{}
	candidates := map[string]*record{}
	for key, r := range b.records {
		if key.clusterID == clusterID && key.host == host && r.Part == model.HealthPartDisk {
			candidates[key.name] = r
		}
	}
	type pair struct {
		disk    int
		name    string
		hours   int64
		written float64
		renamed bool
		group   string
	}
	var pairs []pair
	mixed := map[string]bool{} // 型号、大小一样的那一组里有名字对不上的
	group := func(model string, size int64) string { return model + "/" + strconv.FormatInt(size, 10) }
	for i := range disks {
		d := &disks[i]
		for name, r := range candidates {
			if r.Model != d.Model || r.Size != d.SizeBytes {
				continue
			}
			p := pair{disk: i, name: name, renamed: r.Device != d.Device, group: group(d.Model, d.SizeBytes)}
			if n := len(r.Points); n > 0 && d.ReadAt != nil {
				last := r.Points[n-1]
				if last.Hours != nil && d.PowerOnHours != nil {
					p.hours = *d.PowerOnHours - *last.Hours
				}
				if last.Written != nil && d.WrittenBytes != nil {
					p.written = *d.WrittenBytes - *last.Written
				}
				if p.hours < 0 || p.written < 0 || last.Used != nil && d.EnduranceUsed != nil && *d.EnduranceUsed < *last.Used {
					mixed[p.group] = mixed[p.group] || !p.renamed
					continue
				}
			}
			pairs = append(pairs, p)
		}
	}
	slices.SortFunc(pairs, func(a, b pair) int {
		if a.group != b.group {
			return strings.Compare(a.group, b.group)
		}
		closest := cmp.Or(cmp.Compare(a.hours, b.hours), cmp.Compare(a.written, b.written))
		same := 0
		if a.renamed != b.renamed {
			if same = -1; a.renamed {
				same = 1
			}
		}
		if mixed[a.group] {
			return cmp.Or(closest, same, strings.Compare(a.name, b.name), cmp.Compare(a.disk, b.disk))
		}
		return cmp.Or(same, closest, strings.Compare(a.name, b.name), cmp.Compare(a.disk, b.disk))
	})
	for _, p := range pairs {
		if out[p.disk] == "" && !taken[p.name] {
			out[p.disk], taken[p.name] = p.name, true
		}
	}
	for i := range disks {
		for n := 2; out[i] == ""; n++ { // 换上来的新盘，名字被原来那一块占着
			name := disks[i].Device
			if n > 2 {
				name += "~" + strconv.Itoa(n-1)
			}
			if r := candidates[name]; !taken[name] && (r == nil || len(r.Points) == 0) {
				out[i], taken[name] = name, true
			}
		}
	}
	return out
}

func (b *Book) load(ctx context.Context, clusterID string) error {
	if b.loaded[clusterID] {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	rows, err := b.store.List(ctx, clusterID, resultKind)
	if err != nil {
		return err
	}
	for _, row := range rows {
		host, name, ok := strings.Cut(row.Key, "/")
		r := &record{saved: row.ResultJSON}
		if err := json.Unmarshal([]byte(row.ResultJSON), r); err != nil || !ok {
			log.Warn("一样东西的健康记录读不懂，当作第一次看见它", "key", row.Key, "err", err)
			continue
		}
		b.records[itemKey{clusterID, host, name}] = r
	}
	b.loaded[clusterID] = true
	return nil
}

// save 有变化才写；没有写成的下一遍再写
func (b *Book) save(ctx context.Context, key itemKey, r *record) {
	raw, err := json.Marshal(r)
	if err != nil || string(raw) == r.saved {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	if err := b.store.Upsert(ctx, &database.CapacityResult{ClusterID: key.clusterID, Kind: resultKind, Key: key.row(), ComputedAt: b.now(), ResultJSON: string(raw)}); err != nil {
		log.Warn("记一样东西的健康失败，下一遍再记", "item", key.row(), "err", err)
		return
	}
	r.saved = string(raw)
}

func (b *Book) forget(ctx context.Context, key itemKey) {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()
	if err := b.store.Delete(ctx, key.clusterID, resultKind, key.row()); err != nil {
		log.Warn("删掉已经不在的一样东西的健康记录失败，下一遍再删", "item", key.row(), "err", err)
		return
	}
	delete(b.records, key)
}
