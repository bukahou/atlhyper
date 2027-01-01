// Package telemetrygap 监控数据断没断：采集器停了（查得到、没有新数据）与存监控数据的库查不了，都算断。
//
// 一处判断、两个用处：检测引擎在断着的时候不确认恢复、不把「服务从列表里消失」当成好了（detect/aiops/core）；
// 断满一阵发一条通知（notify/notifier/source）。每份快照判一次，结果留在内存里，主控重启后从下一份快照接着判。
//
// 分清「断了」与「没人访问」靠指标：指标是采集器每十几秒主动拉一次的，没有请求时照样在来；
// 链路与日志由请求触发，安静是正常的。所以从没来过指标的集群不判，只看最新一条数据（指标、链路、日志里最晚的）有多旧
package telemetrygap

import (
	"slices"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/intake/clockdiff"
	"AtlHyper/model_v3/cluster"
)

// StaleAfter 最新一条数据比现在旧这么多就算断（页面上「数据过期」的指标一项用同一个数）
const StaleAfter = 5 * time.Minute

// State 一个集群此刻的判断
type State struct {
	// Broken 断着：来过指标，而最新一条数据超过 StaleAfter 了；或者一次都没查成过，这样超过 StaleAfter 了
	Broken bool
	// QueryFailed 断着是因为库查不了（假 = 查得到，只是没有新数据）
	QueryFailed bool
	// LastDataAt 知道的最新一条数据的时刻；不知道为零。NeverRead 时是从什么时候起查不了
	LastDataAt time.Time
	// NeverRead 库查不了，也不知道以前来没来过数据（存储一直没就绪，主控又刚启动）
	NeverRead bool
	// Since 从什么时候起一直是现在这个结论；中间有一阵没收到快照的（Agent 不在、主控刚启动）从重新收到算起
	Since time.Time
	// JudgedAt 最近一次判的时刻：太久以前的（没有新快照）不作数，见 Fresh
	JudgedAt time.Time
	// NotInstalled 这个集群没有装遥测：没有断不断这回事
	NotInstalled bool

	metricsSeen bool // 来过指标
	// newest 最新一条数据的时刻，照集群自己的钟（LastDataAt 是换成主控的钟之后的）
	newest time.Time
	// failingFrom 从什么时候起一直查不了，照集群自己的钟；查得了为零
	failingFrom time.Time
}

// Fresh 到 now 为止这个判断还作不作数：之后一直没收到快照的（Agent 失联、停推）不知道数据断没断
func (s State) Fresh(now time.Time) bool {
	return !s.JudgedAt.IsZero() && now.Sub(s.JudgedAt) <= cluster.SnapshotStaleAfter
}

// There 主控的钟的 at，照集群自己的钟是几点
func (s State) There(at time.Time) time.Time {
	if s.newest.IsZero() {
		return at
	}
	return at.Add(s.newest.Sub(s.LastDataAt))
}

// Memory 各集群最近一次的判断（并发安全）
type Memory struct {
	mu     sync.Mutex
	states map[string]State
}

// NewMemory 创建一个空的 Memory
func NewMemory() *Memory { return &Memory{states: map[string]State{}} }

// Observe 按刚收到的一份快照判一次并记下；m 为 nil 时不判（一律没断）
func (m *Memory) Observe(clusterID string, snap *cluster.ClusterSnapshot, now time.Time) State {
	if m == nil {
		return State{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.states[clusterID]
	next := judge(prev, snap, now)
	next.JudgedAt, next.Since = now, prev.Since
	if prev.Broken != next.Broken || !prev.Fresh(now) {
		next.Since = now
	}
	m.states[clusterID] = next
	return next
}

// Current 这个集群最近一次的判断；还没判过时 ok = false
func (m *Memory) Current(clusterID string) (State, bool) {
	if m == nil {
		return State{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.states[clusterID]
	return s, ok
}

// judge 按快照里各信号最新一条的时刻判：与快照自己的采集时刻比（都是集群的钟），两边的时钟差几分钟、快照送得慢都不当成断了。这一份看不出来的（Agent 刚启动、第一次还没查完；库查不了）沿用以前知道的
func judge(prev State, snap *cluster.ClusterSnapshot, now time.Time) State {
	if snap.TelemetryNotInstalled() {
		return State{NotInstalled: true}
	}
	s := State{newest: prev.newest, metricsSeen: prev.metricsSeen, failingFrom: prev.failingFrom}
	shift := time.Duration(0)
	if snap != nil {
		shift = clockdiff.Shift(snap.FetchedAt, now)
	}
	there := now.Add(-shift) // 集群的钟此刻几点
	if snap != nil && snap.OTel != nil {
		s.see(snap.OTel, there)
	}
	s.Broken = s.metricsSeen && there.Sub(s.newest) > StaleAfter
	switch {
	case !s.newest.IsZero():
		s.LastDataAt = s.newest.Add(shift)
	case s.QueryFailed:
		s.NeverRead, s.LastDataAt, s.Broken = true, s.failingFrom.Add(shift), there.Sub(s.failingFrom) > StaleAfter
	}
	s.QueryFailed = s.QueryFailed && s.Broken
	return s
}

func (s *State) see(otel *cluster.OTelSnapshot, now time.Time) {
	latest := func(at time.Time) {
		if at.After(now) { // 来源的钟快了：当刚来的
			at = now
		}
		if at.After(s.newest) {
			s.newest = at
		}
	}
	if f := otel.Freshness; f != nil && !f.MetricsAt.IsZero() {
		s.metricsSeen, s.failingFrom = true, time.Time{}
		latest(f.MetricsAt)
		latest(f.TracesAt)
		latest(f.LogsAt)
		return
	}
	if i := slices.IndexFunc(otel.StaleSignals, func(k cluster.StaleKind) bool { return k.Kind == cluster.OTelSignalNodeMetrics }); i >= 0 {
		s.QueryFailed = true
		if s.failingFrom.IsZero() {
			s.failingFrom = now
		}
		if at := otel.StaleSignals[i].LastSuccessAt; !at.IsZero() { // 主控重启之后靠它知道从什么时候起查不了
			s.metricsSeen = true
			latest(at)
		}
		return
	}
	s.failingFrom = time.Time{}
	// 没报各信号的时刻（旧版 Agent、没有读系统表的权限）：节点指标与别的信号同时都没了才当没有新数据
	s.metricsSeen = s.metricsSeen || len(otel.MetricsNodes) > 0
	if len(otel.MetricsNodes) > 0 || len(otel.APMServices) > 0 || len(otel.RuntimeNow) > 0 || (otel.LogsSummary != nil && len(otel.LogsSummary.SeverityCounts) > 0) {
		latest(now)
	}
}
