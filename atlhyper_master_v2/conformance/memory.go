package conformance

import (
	"sort"
	"sync"

	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

var log = logger.Module("Conformance")

// Memory 各集群最近一次的体检完整结果（接了存放处时另存一份，重启后读回来，见 report_store.go）。满足 processor.SnapshotEnricher：
// 快照进 DataHub 之前，把只带时刻与摘要的那几份补成记下的完整结果，读快照的各处看到的都是完整的；
// 立刻重查过的服务按现查的结果（见 NoteRecheck）
type Memory struct {
	mu     sync.Mutex
	latest map[string]*apm.ConformanceReport
	// rechecks 集群 → 服务名 → 立刻重查的结果（这个服务名各命名空间、各环境的几份，带现查的时刻）；
	// 整份自查的时刻晚于它时作废（那次自查已经查过这个服务）
	rechecks map[string]map[string]*apm.ConformanceReport

	store ReportStore      // 存放处；nil = 只在内存里
	spawn func(run func()) // 在后台跑（测试换成当场跑）
}

// NewReportMemory 创建体检结果的记忆
func NewReportMemory() *Memory {
	return &Memory{latest: map[string]*apm.ConformanceReport{}, rechecks: map[string]map[string]*apm.ConformanceReport{},
		spawn: func(run func()) { go run() }}
}

// NoteRecheck 记下立刻重查一个服务名的结果（report 的 Services 是这个服务名的几份，已带现查的时刻）：
// 之后进 DataHub 的快照里这个服务名按它，直到整份自查的时刻晚于它
func (m *Memory) NoteRecheck(clusterID, name string, report *apm.ConformanceReport) {
	if report == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.rechecks[clusterID] == nil {
		m.rechecks[clusterID] = map[string]*apm.ConformanceReport{}
	}
	m.rechecks[clusterID][name] = report
}

// withRechecks 整份结果并上这个集群还有效的现查结果（换掉同名服务的几份）；没有要并的时原样返回。
// 不改传入的那一份（已进 DataHub 的快照共用它）。调用方持锁
func (m *Memory) withRechecks(clusterID string, report *apm.ConformanceReport) *apm.ConformanceReport {
	byName := m.rechecks[clusterID]
	if report == nil || !report.Full || len(byName) == 0 {
		return report
	}
	for name, rc := range byName {
		if !rc.CheckedAt.After(report.CheckedAt) {
			delete(byName, name) // 整份自查晚于现查：作废
		}
	}
	if len(byName) == 0 {
		delete(m.rechecks, clusterID)
		return report
	}
	merged := make([]apm.ServiceConformance, 0, len(report.Services))
	for _, s := range report.Services {
		if _, ok := byName[s.Name]; !ok {
			merged = append(merged, s)
		}
	}
	for _, rc := range byName {
		merged = append(merged, rc.Services...)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		a, b := merged[i], merged[j]
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Environment < b.Environment
	})
	out := *report
	out.Services = merged
	return &out
}

// EnrichSnapshot 带完整结果的记下；只带时刻与摘要的、摘要与记下的相同时补成记下的（时刻用这一份的），
// 不同时沿用记下的（带完整结果的那一份没送到，等 Agent 下次带）；没有记下的就原样（= 还没到）。
// 快照不带体检（旧版 Agent）时忘掉这个集群记下的
func (m *Memory) EnrichSnapshot(clusterID string, snap *cluster.ClusterSnapshot) {
	if snap == nil || snap.OTel == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	got := snap.OTel.Conformance
	switch {
	case got == nil:
		if _, ok := m.latest[clusterID]; ok {
			delete(m.latest, clusterID)
			log.Info("这个集群的快照不再带接入体检，忘掉记下的结果", "cluster", clusterID)
		}
		delete(m.rechecks, clusterID)
	case got.Full:
		if prev := m.latest[clusterID]; prev == nil || prev.Digest != got.Digest {
			log.Info("收到接入体检结果", "cluster", clusterID, "services", len(got.Services), "checkedAt", got.CheckedAt)
		}
		m.latest[clusterID] = got
		m.save(clusterID, got)
		snap.OTel.Conformance = m.withRechecks(clusterID, got)
	default:
		prev := m.latest[clusterID]
		if prev == nil {
			return
		}
		if prev.Digest == got.Digest && got.CheckedAt.After(prev.CheckedAt) {
			// 已进 DataHub 的快照共用记下的那一份：换一份新的，不改它
			updated := *prev
			updated.CheckedAt = got.CheckedAt
			prev = &updated
			m.latest[clusterID] = prev
		}
		snap.OTel.Conformance = m.withRechecks(clusterID, prev)
	}
}
