// Package loggap 记住各集群日志平时最长的空档：日志超过 15 分钟没来、链路还在来时，
// 比这个空档还长才算日志断流；在它以内是这个集群本来就少打日志。
//
// 数据来自快照里 Agent 报的日志表最新时刻（cluster.SignalFreshness.LogsAt），相邻两次推进之间就是一段空档。
// 只在内存里：主控重启后从头学，没学满一个窗口之前不判断流（宁可少报，不在重启后成批报）
package loggap

import (
	"sync"
	"time"

	"AtlHyper/model_v3/cluster"
)

const (
	// Window 学多久：记住最近 24 小时里的空档（含一个昼夜，夜里少打日志的那段也在里面），也要连续看满这么久才算学满
	Window = 24 * time.Hour
	// watchBreak 两次快照之间隔了这么久算没看着（Agent 断开、主控卡住）：中间的推进量不准，那一段不记，学习从头计时
	watchBreak = 5 * time.Minute
	// minGap 短于它的空档不记：判断只在日志超过 15 分钟没来时才用得着平时的空档
	minGap = time.Minute
)

// Baseline 一个集群日志平时最长的空档
type Baseline struct {
	// Learned 已经连续看满 Window（期间没有断开超过 watchBreak）
	Learned bool
	// MaxGap 最近 Window 里最长的一次空档（日志最新时刻两次推进之间）；一次都没有超过 minGap 的为 0
	MaxGap time.Duration
}

type gap struct {
	end    time.Time
	length time.Duration
}

type clusterState struct {
	watchSince time.Time // 这一次连续看着的起点
	lastSeen   time.Time // 最近一次看到带日志最新时刻的快照
	logsAt     time.Time // 看到的日志最新时刻
	gaps       []gap     // Window 内记下的空档（从早到晚）
}

// Memory 各集群日志最新时刻的推进记录。满足 processor.SnapshotEnricher（只看，不改快照）
type Memory struct {
	mu       sync.Mutex
	clusters map[string]*clusterState
	now      func() time.Time
}

// NewMemory 创建日志空档的记忆
func NewMemory() *Memory {
	return &Memory{clusters: map[string]*clusterState{}, now: time.Now}
}

// EnrichSnapshot 快照进 DataHub 之前记下这一轮的日志最新时刻
func (m *Memory) EnrichSnapshot(clusterID string, snap *cluster.ClusterSnapshot) {
	if snap == nil || snap.OTel == nil || snap.OTel.Freshness == nil {
		return
	}
	m.Observe(clusterID, snap.OTel.Freshness.LogsAt, m.now())
}

// Observe 在 now 看到这个集群的日志最新时刻是 logsAt（零值 = 这一轮没报，不记）
func (m *Memory) Observe(clusterID string, logsAt, now time.Time) {
	if logsAt.IsZero() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.clusters[clusterID]
	switch {
	case st == nil:
		m.clusters[clusterID] = &clusterState{watchSince: now, lastSeen: now, logsAt: logsAt}
		return
	case now.Sub(st.lastSeen) > watchBreak:
		// 中间没看着：这次的推进量里可能有好几次没看到的推进，不当一段空档记；连续看着的计时从头来
		st.watchSince, st.logsAt = now, logsAt
	case logsAt.After(st.logsAt):
		if g := logsAt.Sub(st.logsAt); g >= minGap {
			st.gaps = append(st.gaps, gap{end: logsAt, length: g})
		}
		st.logsAt = logsAt
	}
	st.lastSeen = now
	cut := 0
	for cut < len(st.gaps) && now.Sub(st.gaps[cut].end) > Window {
		cut++
	}
	st.gaps = st.gaps[cut:]
}

// UsualGap 这个集群到 now 为止日志平时最长的空档；没看过、或最近没看着（超过 watchBreak）时 Learned = false
func (m *Memory) UsualGap(clusterID string, now time.Time) Baseline {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.clusters[clusterID]
	if st == nil || now.Sub(st.lastSeen) > watchBreak {
		return Baseline{}
	}
	out := Baseline{Learned: now.Sub(st.watchSince) >= Window}
	for _, g := range st.gaps {
		if now.Sub(g.end) <= Window && g.length > out.MaxGap {
			out.MaxGap = g.length
		}
	}
	return out
}
