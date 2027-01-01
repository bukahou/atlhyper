package machines

import (
	"sync"
	"time"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// readingWhileHeard 最近这么久之内还收到过它的数据，快照里的指标才当成它现在的。停下来之后 Station 还会列着它几分钟，
// 只是各项按各自的回看时间一样样查不到了：那时的是残缺的，不能盖掉最后一次完整的
const readingWhileHeard = time.Minute

// readings 各台最近一次的指标：没有声音之后快照里就没有它了，还要说得出磁盘最后是多少。只在内存里
type readings struct {
	mu   sync.RWMutex
	last map[string]*metrics.NodeMetrics // 「集群/名字」
}

// EnrichSnapshot 记下快照里各台机器的指标、它们上面的脚本与容器、没有收下的数据（processor.SnapshotEnricher）；
// 把它们上面跑着哪些服务写回快照（OTelSnapshot.OutsideServices）
func (s *Service) EnrichSnapshot(clusterID string, snap *cluster.ClusterSnapshot) {
	if snap == nil || snap.OTel == nil {
		return
	}
	s.nameSystems(clusterID, snap.OTel.Machines)
	s.noteReadings(clusterID, snap.OTel.Machines)
	s.noteScripts(clusterID, snap.OTel.MachineScripts)
	s.noteContainers(clusterID, snap.OTel.MachineContainers)
	s.noteDrops(clusterID, snap.OTel.MachineLogDrops, snap.OTel.MachineAppDrops)
	snap.OTel.OutsideServices = s.noteApps(clusterID, snap.OTel)
}

// nameSystems 每台是什么系统写进它的指标：Station 不知道，那台机器上的 Agent 报给主控的
func (s *Service) nameSystems(clusterID string, list []metrics.NodeMetrics) {
	if len(list) == 0 {
		return
	}
	for _, m := range s.registry.list(clusterID) {
		if m.Installed == nil || m.Installed.System == "" {
			continue
		}
		for i := range list {
			if list[i].NodeName == m.Name {
				list[i].Platform = m.Installed.System
			}
		}
	}
}

func (s *Service) noteReadings(clusterID string, list []metrics.NodeMetrics) {
	if len(list) == 0 {
		return
	}
	s.readings.mu.Lock()
	defer s.readings.mu.Unlock()
	if s.readings.last == nil {
		s.readings.last = map[string]*metrics.NodeMetrics{}
	}
	now := s.now()
	for _, m := range s.registry.list(clusterID) {
		if now.Sub(m.LastSeenAt) > readingWhileHeard {
			continue
		}
		for i := range list {
			if list[i].NodeName == m.Name {
				reading := list[i]
				s.readings.last[clusterID+"/"+m.Name] = &reading
			}
		}
	}
}

// LastReading 这台最近一次的指标；主控起来之后还没有过时为 nil
func (s *Service) LastReading(m Machine) *metrics.NodeMetrics {
	s.readings.mu.RLock()
	defer s.readings.mu.RUnlock()
	return s.readings.last[m.ClusterID+"/"+m.Name]
}

func (s *Service) forgetReading(m Machine) {
	s.readings.mu.Lock()
	defer s.readings.mu.Unlock()
	delete(s.readings.last, m.ClusterID+"/"+m.Name)
}
