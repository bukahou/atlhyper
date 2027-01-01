// Package clockdiff 各集群的时钟与主控差多少：拿快照里 Agent 写的采集时刻（FetchedAt）与收到它的时刻比。
//
// 集群里的数据都带着集群自己的时刻。差几分钟时，拿主控现在的时刻去量「最新一条数据有多旧」会把好好的数据当成断了，
// 所以量新旧之前先按差的这么多换过来（Shift）；差过 Noticeable 时另外告诉人（notify/notifier/source），页面顶栏也写着。
//
// 快照从采集到收到一般不到几秒。Agent 一次采集与送出都有时限，迟到不了几分钟，所以一直差着一分钟以上的是时钟
package clockdiff

import (
	"sync"
	"time"

	"AtlHyper/model_v3/cluster"
)

const (
	// Noticeable 差到这么多才算两边的时钟不一样：有对时的机器之间不到一秒，采集与送达再慢也不到它
	Noticeable = time.Minute
	// window 取这么久里差得最少的那一份：偶尔有一份送得慢，不改结论
	window = 10 * time.Minute
)

// Shift 集群自己写的时刻加上它，就是主控的时刻；差不到 Noticeable 的不换（为零）
func Shift(fetchedAt, now time.Time) time.Duration {
	if fetchedAt.IsZero() {
		return 0
	}
	if d := now.Sub(fetchedAt); d.Abs() > Noticeable {
		return d
	}
	return 0
}

// Diff 一个集群的时钟此刻与主控差多少
type Diff struct {
	// Behind 集群的时钟比主控慢多少（负 = 快）；差不到 Noticeable 时也照实给
	Behind time.Duration
	// Since 从什么时候起一直差过 Noticeable；没有差过为零。JudgedAt 最近一份快照什么时候收到的
	Since, JudgedAt time.Time
}

// Off 差过 Noticeable
func (d Diff) Off() bool { return d.Behind.Abs() > Noticeable }

type lag struct {
	at     time.Time
	behind time.Duration
}

type clusterClock struct {
	lags    []lag
	fetched time.Time // 上一份的采集时刻
	diff    Diff
}

// Memory 各集群最近的差（并发安全）。满足 processor.SnapshotEnricher（只看，不改快照）
type Memory struct {
	mu       sync.Mutex
	clusters map[string]*clusterClock
	nodes    map[string]*nodeClocks // 各台节点的（nodes.go）
}

// NewMemory 创建一个空的 Memory
func NewMemory() *Memory { return &Memory{clusters: map[string]*clusterClock{}} }

// EnrichSnapshot 快照进 DataHub 之前记下这一份差多少
func (m *Memory) EnrichSnapshot(clusterID string, snap *cluster.ClusterSnapshot) {
	if snap != nil {
		now := time.Now()
		m.Observe(clusterID, snap.FetchedAt, now)
		m.observeNodes(clusterID, snap, now)
	}
}

// Observe 收下一份快照的采集时刻；now 是主控收到它的时刻
func (m *Memory) Observe(clusterID string, fetchedAt, now time.Time) {
	if m == nil || fetchedAt.IsZero() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.clusters[clusterID]
	if c == nil {
		c = &clusterClock{}
		m.clusters[clusterID] = c
	}
	if fetchedAt.Before(c.fetched) { // 采集时刻往回走：集群的钟刚被调慢，之前量的不作数
		c.lags = nil
	}
	c.fetched = fetchedAt
	c.lags = append(c.lags, lag{now, now.Sub(fetchedAt)})
	old := 0
	for now.Sub(c.lags[old].at) > window {
		old++
	}
	c.lags = c.lags[old:]
	least := c.lags[0].behind
	for _, l := range c.lags[1:] {
		least = min(least, l.behind)
	}
	c.diff.Behind, c.diff.JudgedAt = least, now
	switch {
	case !c.diff.Off():
		c.diff.Since = time.Time{}
	case c.diff.Since.IsZero():
		c.diff.Since = now
	}
}

// Current 这个集群的差；一份快照都没收到过时 ok 为假
func (m *Memory) Current(clusterID string) (Diff, bool) {
	if m == nil {
		return Diff{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.clusters[clusterID]
	if c == nil {
		return Diff{}, false
	}
	return c.diff, true
}

// ShiftOf 看最近一份快照里的时刻时要加多少（主控的时刻）；差不到 Noticeable 的为零
func (m *Memory) ShiftOf(clusterID string) time.Duration {
	if d, ok := m.Current(clusterID); ok && d.Off() {
		return d.Behind
	}
	return 0
}
