package platformhealth

import (
	"fmt"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/metrics"
)

const (
	// fastReadingsMin 至少见过这么多次快的读数，才认定这块盘平时快
	fastReadingsMin = 3
	// diskReadingGap 两次读数隔这么久以内才算连着（节点指标 30 秒刷新一次，一次查询失败要到下一个周期）
	diskReadingGap = 2 * time.Minute
)

// diskKey 一台节点的一块盘
type diskKey struct{ node, device string }

// diskState 一块盘：过两条线各从什么时候起、平时快不快
type diskState struct {
	readAt        time.Time // 最近一次读数的时刻（同一份读数会随几份快照重复送来，只算一次）
	highSince     time.Time // 连着过「高」那条线的起点；没过为零
	criticalSince time.Time
	ms            float64
	fast, normal  int // 没过线的读数里，快的几次、一共几次
}

// isFast 平时写入比 DiskFastMs 快：固态盘。机械盘与没见过它平时多快的（Master 刚启动就已经卡着）为假
func (d *diskState) isFast() bool { return d.fast >= fastReadingsMin && d.fast*2 > d.normal }

// diskBook 一个集群各盘的状态（调用方保证不并发）
type diskBook struct {
	disks map[diskKey]*diskState
}

func newDiskBook() *diskBook { return &diskBook{disks: map[diskKey]*diskState{}} }

// diskReading 一块盘这一次的读数
type diskReading struct {
	key diskKey
	at  time.Time
	ms  float64
}

// diskReadings 各节点写得够多的盘；同一块盘的几个分区共用一个读数，只取一次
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
			if seen[key] || d.WriteIOPS*60 < model.DiskWriteMinPerMinute || d.DeviceMapperVolume() {
				continue
			}
			seen[key] = true
			out = append(out, diskReading{key: key, at: at, ms: d.AwaitWriteMs})
		}
	}
	return out
}

// observe 记下这一次的读数
func (b *diskBook) observe(readings []diskReading) {
	for _, r := range readings {
		st := b.disks[r.key]
		if st == nil {
			st = &diskState{}
			b.disks[r.key] = st
		}
		if !r.at.After(st.readAt) {
			continue
		}
		if r.at.Sub(st.readAt) > diskReadingGap { // 中间断过：重新计时
			st.highSince, st.criticalSince = time.Time{}, time.Time{}
		}
		st.readAt, st.ms = r.at, r.ms
		st.highSince = since(st.highSince, r.ms >= model.DiskWriteHighMs, r.at)
		st.criticalSince = since(st.criticalSince, r.ms >= model.DiskWriteCriticalMs, r.at)
		if r.ms < model.DiskWriteHighMs {
			st.normal++
			if r.ms <= model.DiskFastMs {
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

// judgeDisk 磁盘写入慢不慢：过「高」那条线满 2 分钟（只看平时快的盘），过「严重」那条线满 1 分钟（都看）
func (b *diskBook) judgeDisk(r round, collected bool) verdict {
	if !collected {
		return verdict{row: unknownRow(model.PlatformRowDiskWrite, model.NewPhrase(model.PlatformDiskNoData, nil)), unknown: true}
	}
	now := r.agentNow()
	v := verdict{}
	var slowest, waiting *diskState
	var slowestKey, waitingKey diskKey
	keys := make([]diskKey, 0, len(b.disks))
	for key, st := range b.disks {
		if now.Sub(st.readAt) > diskReadingGap+time.Minute { // 不写了、或盘没了：不再说它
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
		if slowest == nil || st.ms > slowest.ms {
			slowest, slowestKey = st, key
		}
		switch {
		case held(st.criticalSince, st.readAt, model.DiskWriteCriticalFor):
			v.faults = append(v.faults, diskFault(key, st, st.criticalSince, aiops.PlatformWriteStalled, model.PlatformRiskCritical))
		case st.isFast() && held(st.highSince, st.readAt, model.DiskWriteHighFor):
			v.faults = append(v.faults, diskFault(key, st, st.highSince, aiops.PlatformWriteSlow, model.PlatformRiskHigh))
		case !st.criticalSince.IsZero() || (st.isFast() && !st.highSince.IsZero()):
			if waiting == nil || st.ms > waiting.ms {
				waiting, waitingKey = st, key
			}
		}
	}
	sort.SliceStable(v.faults, func(i, j int) bool { return v.faults[i].Risk > v.faults[j].Risk })
	params := func(key diskKey, st *diskState) map[string]any {
		return map[string]any{"node": key.node, "device": key.device, "ms": st.ms}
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
	case waiting != nil:
		v.row = rowOf(model.PlatformRowDiskWrite, model.ToneWarn, model.PlatformDiskPending, params(waitingKey, waiting))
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
		Detail: fmt.Sprintf("%s 的 %s 写入平均要 %s（最近 5 分钟平均）", key.node, key.device, msText(st.ms))}
}
