package platformhealth

import (
	"fmt"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

const (
	// fastReadingsMin 至少见过这么多次快的读数，才认定这块盘平时快
	fastReadingsMin = 3
	// diskReadingGap 两次读数隔这么久以内才算连着（节点指标 30 秒刷新一次，一次查询失败要到下一个周期）
	diskReadingGap = 2 * time.Minute
	// diskReadingLost 这么久没有新读数：指标断了，或那块盘不写（写不成）了
	diskReadingLost = diskReadingGap + time.Minute
)

// diskKey 一台节点的一块盘
type diskKey struct{ node, device string }

// diskState 一块盘：过两条线各从什么时候起、平时快不快（都按 measure 那个数）
type diskState struct {
	measure       string    // 看的是哪个数（model.DiskMeasure*）
	seen          int       // 按这个数看过几次
	readAt        time.Time // 最近一次读数的时刻（同一份读数会随几份快照重复送来，只算一次）
	highSince     time.Time // 连着过「高」那条线的起点；没过为零
	criticalSince time.Time
	ms            float64
	fast, normal  int // 没过线的读数里，快的几次、一共几次
	// faulted 判过出事、之后还没见它回到线内：没有新读数时不当成好了
	faulted bool
}

// isFast 平时比 DiskFastMs 快：固态盘。机械盘与没见过它平时多快的（Master 刚启动就已经卡着）为假
func (d *diskState) isFast() bool { return d.fast >= fastReadingsMin && d.fast*2 > d.normal }

// diskBook 一个集群各盘的状态（调用方保证不并发）
type diskBook struct {
	disks map[diskKey]*diskState
}

func newDiskBook() *diskBook { return &diskBook{disks: map[diskKey]*diskState{}} }

// diskReading 一块盘这一次的读数
type diskReading struct {
	key   diskKey
	at    time.Time
	write measured
	flush *measured // nil = 没有这个数，或这块盘从来不刷
}

// measured 一个数：平均耗时、次数够不够
type measured struct {
	measure string
	ms      float64
	few     bool // 一分钟不到 DiskWriteMinPerMinute 次
}

// diskReadings 各节点的盘；同一块盘的几个分区共用一个读数，只取一次
func diskReadings(nodes []metrics.NodeMetrics, fallback time.Time) []diskReading {
	var out []diskReading
	seen := map[diskKey]bool{}
	for i := range nodes {
		n := &nodes[i]
		at := n.Timestamp
		if at.IsZero() {
			at = fallback
		}
		for _, d := range n.Disks {
			key := diskKey{n.NodeName, metrics.BlockDevice(d.Device)}
			// device-mapper 的卷（LVM 等）底下是同一块物理盘，不重复说
			if seen[key] || d.DeviceMapperVolume() {
				continue
			}
			seen[key] = true
			r := diskReading{key: key, at: at, write: measured{model.DiskMeasureWrite, d.AwaitWriteMs, d.WriteIOPS*60 < model.DiskWriteMinPerMinute}}
			if f := d.Flush; f != nil && f.PerMinute > 0 {
				r.flush = &measured{model.DiskMeasureFlush, f.AwaitMs, f.PerMinute < model.DiskWriteMinPerMinute}
			}
			out = append(out, r)
		}
	}
	return out
}

// nodesWithDisks 哪几台节点有新的磁盘指标（ClickHouse 断了时送来的一直是同一份旧的，不算）
func nodesWithDisks(nodes []metrics.NodeMetrics, now time.Time) map[string]bool {
	out := map[string]bool{}
	for i := range nodes {
		if n := &nodes[i]; len(n.Disks) > 0 && (n.Timestamp.IsZero() || now.Sub(n.Timestamp) <= diskReadingLost) {
			out[n.NodeName] = true
		}
	}
	return out
}

// pick 这一次看哪个数。刷写更准（写入进了盘自己的缓存就算写完，盘卡住时不一定跟着慢）：刷得够多就看刷写；
// 没有这个数、或刷得太少的看写入。刚才一直看刷写的先不换成写入，当这一次没有读数：两个数不来回换，刷不成了也不当成好了
func (d *diskState) pick(r diskReading) (measured, bool) {
	if r.flush != nil && d.counts(r.at, *r.flush) {
		return *r.flush, true
	}
	if d.staysOnFlush(r.at) {
		return measured{}, false
	}
	return r.write, d.counts(r.at, r.write)
}

func (d *diskState) staysOnFlush(at time.Time) bool {
	if d == nil || d.measure != model.DiskMeasureFlush {
		return false
	}
	if d.faulted {
		return at.Sub(d.readAt) <= diskReadingLost+holdUnknown
	}
	return d.seen >= fastReadingsMin && at.Sub(d.readAt) <= diskReadingLost
}

// counts 次数太少的读数算不算：几次的平均一般说明不了什么（机械盘停转后醒来那一次就要好几秒），
// 只有每次都要过「严重」那条线、而且它刚才还在出事，或平时快、刚才次数还多时才算 —— 那是卡得只做得成几次了
func (d *diskState) counts(at time.Time, m measured) bool {
	if !m.few {
		return true
	}
	if d == nil || d.measure != m.measure {
		return false
	}
	if d.faulted && m.measure == model.DiskMeasureFlush && m.ms < model.DiskWriteHighMs { // 刷得成、也不慢了：本来就刷得不多的盘好了
		return true
	}
	return m.ms >= model.DiskWriteCriticalMs && (d.faulted || (d.isFast() && at.Sub(d.readAt) <= diskReadingGap))
}

// observe 记下这一次的读数
func (b *diskBook) observe(readings []diskReading) {
	for _, r := range readings {
		st := b.disks[r.key]
		m, ok := st.pick(r)
		if !ok {
			continue
		}
		if st == nil {
			st = &diskState{}
			b.disks[r.key] = st
		}
		if !r.at.After(st.readAt) {
			continue
		}
		stillBad := st.faulted && m.ms >= model.DiskWriteHighMs // 正在出事、换了个数或中间断过之后还慢的接着算
		if st.measure != m.measure {
			if !stillBad { // 平时多快、过线多久都按这个数重新看
				*st = diskState{}
			}
			st.measure, st.seen = m.measure, 0
		}
		if r.at.Sub(st.readAt) > diskReadingGap && !stillBad { // 中间断过：重新计时
			st.highSince, st.criticalSince = time.Time{}, time.Time{}
		}
		st.seen++
		st.readAt, st.ms = r.at, m.ms
		st.highSince = since(st.highSince, m.ms >= model.DiskWriteHighMs, r.at)
		st.criticalSince = since(st.criticalSince, m.ms >= model.DiskWriteCriticalMs, r.at)
		if m.ms < model.DiskWriteHighMs {
			st.normal++
			if m.ms <= model.DiskFastMs {
				st.fast++
			}
		}
	}
}

func since(from time.Time, over bool, at time.Time) time.Time {
	switch {
	case !over:
		return time.Time{}
	case from.IsZero():
		return at
	}
	return from
}

// judgeDisk 磁盘写入慢不慢（刷写平均，没有时写入平均，见 pick）：过「高」那条线满 2 分钟（只看平时快的盘），过「严重」那条线满 1 分钟（都看）
// 判过出事的盘没有新读数了（指标断了，或一次都写不成）：查不到不等于好了，那台按没查到留着上一次的判断。
// measured 是有新磁盘指标的节点
func (b *diskBook) judgeDisk(r round, measured map[string]bool) verdict {
	if len(measured) == 0 {
		return verdict{row: unknownRow(model.PlatformRowDiskWrite, model.NewPhrase(model.PlatformDiskNoData, nil)), unknown: true}
	}
	now := r.agentNow()
	v := verdict{unknownNodes: map[string]bool{}}
	var slowest, waiting, lost *diskState
	var slowestKey, waitingKey, lostKey diskKey
	keys := make([]diskKey, 0, len(b.disks))
	for key, st := range b.disks {
		if age := now.Sub(st.readAt); age > diskReadingLost && (!st.faulted || age > diskReadingLost+holdUnknown) { // 不写了、或盘没了：不再说它
			delete(b.disks, key)
			continue
		}
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].node != keys[j].node {
			return keys[i].node < keys[j].node
		}
		return keys[i].device < keys[j].device
	})
	for _, key := range keys {
		st := b.disks[key]
		if now.Sub(st.readAt) > diskReadingLost {
			v.unknownNodes[key.node] = true
			if lost == nil {
				lost, lostKey = st, key
			}
			continue
		}
		if slowest == nil || st.ms > slowest.ms {
			slowest, slowestKey = st, key
		}
		switch {
		case held(st.criticalSince, st.readAt, model.DiskWriteCriticalFor):
			st.faulted = true
			v.faults = append(v.faults, diskFault(key, st, st.criticalSince, aiops.PlatformWriteStalled, model.PlatformRiskCritical))
		case st.isFast() && held(st.highSince, st.readAt, model.DiskWriteHighFor):
			st.faulted = true
			v.faults = append(v.faults, diskFault(key, st, st.highSince, aiops.PlatformWriteSlow, model.PlatformRiskHigh))
		case !st.criticalSince.IsZero() || (st.isFast() && !st.highSince.IsZero()):
			if waiting == nil || st.ms > waiting.ms {
				waiting, waitingKey = st, key
			}
		default:
			st.faulted = false // 回到线内（机械盘几百毫秒也是）：之后没有读数就是不写了
		}
	}
	sort.SliceStable(v.faults, func(i, j int) bool { return v.faults[i].Risk > v.faults[j].Risk })
	params := func(key diskKey, st *diskState) map[string]any {
		return map[string]any{"node": key.node, "device": key.device, "measure": st.measure, "ms": st.ms}
	}
	switch {
	case len(v.faults) > 0:
		worst := b.worstOf(v.faults[0], keys)
		p := params(worst, b.disks[worst])
		v.row = rowOf(model.PlatformRowDiskWrite, model.ToneCrit, model.PlatformDiskSlow, p)
		if len(v.faults) > 1 {
			v.row.Text.Code, p["more"] = model.PlatformDiskSlowMore, len(v.faults)-1
		}
		v.row.Subject = v.faults[0].SubjectKey
	case lost != nil:
		v.row = unknownRow(model.PlatformRowDiskWrite, model.NewPhrase(model.PlatformDiskLost, map[string]any{"node": lostKey.node, "device": lostKey.device, "measure": lost.measure}))
		v.row.Subject = nodeSubject(lostKey.node)
	case waiting != nil:
		v.row = rowOf(model.PlatformRowDiskWrite, model.ToneWarn, model.PlatformDiskPending, params(waitingKey, waiting))
	case r.readyWithout(measured) != "":
		v.row = unknownRow(model.PlatformRowDiskWrite, model.NewPhrase(model.PlatformDiskPartial, map[string]any{"node": r.readyWithout(measured)}))
	case slowest != nil:
		v.row = rowOf(model.PlatformRowDiskWrite, model.ToneOK, model.PlatformDiskOK, params(slowestKey, slowest))
	default:
		v.row = rowOf(model.PlatformRowDiskWrite, model.ToneOK, model.PlatformDiskIdle, nil)
	}
	return v
}

// worstOf 这处不正常说的那台节点上最慢的那块盘
func (b *diskBook) worstOf(f aiops.PlatformFault, keys []diskKey) diskKey {
	var worst diskKey
	for _, k := range keys {
		if k.node == f.Node && (worst.node == "" || b.disks[k].ms > b.disks[worst].ms) {
			worst = k
		}
	}
	return worst
}

func held(from, until time.Time, atLeast time.Duration) bool {
	return !from.IsZero() && until.Sub(from) >= atLeast
}

func diskFault(key diskKey, st *diskState, since time.Time, reason string, risk float64) aiops.PlatformFault {
	return aiops.PlatformFault{SubjectKey: nodeSubject(key.node), Node: key.node, Metric: aiops.MetricDiskWrite, Reason: reason, Since: since, Risk: risk,
		Detail: fmt.Sprintf("%s 的 %s %s平均要 %s（最近 %d 分钟平均）", key.node, key.device, measureWords[st.measure], msText(st.ms), measureMinutes[st.measure])}
}

// measureMinutes 这两个数各是多长一段的平均（Agent 查的窗口）
var measureMinutes = map[string]int{model.DiskMeasureFlush: 1, model.DiskMeasureWrite: 5}

// readyWithout 就绪的节点里第一台（按名字）没有磁盘指标的；都有时为空串
func (r round) readyWithout(measured map[string]bool) string {
	first := ""
	for node := range r.ready {
		if !measured[node] && !r.nodeAway(node) && (first == "" || node < first) {
			first = node
		}
	}
	return first
}
