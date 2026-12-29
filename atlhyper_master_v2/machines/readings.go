package machines

import (
	"sync"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// readings 各台最近一次的指标：没有声音之后快照里就没有它了，还要说得出磁盘最后是多少。只在内存里
type readings struct {
	mu   sync.RWMutex
	last map[string]*metrics.NodeMetrics // 「集群/名字」
}

// EnrichSnapshot 记下快照里各台机器的指标（processor.SnapshotEnricher）；不改快照
func (s *Service) EnrichSnapshot(clusterID string, snap *cluster.ClusterSnapshot) {
	if snap == nil || snap.OTel == nil || len(snap.OTel.Machines) == 0 {
		return
	}
	s.readings.mu.Lock()
	defer s.readings.mu.Unlock()
	if s.readings.last == nil {
		s.readings.last = map[string]*metrics.NodeMetrics{}
	}
	for _, m := range s.registry.list(clusterID) {
		for i := range snap.OTel.Machines {
			if snap.OTel.Machines[i].NodeName == m.Name {
				reading := snap.OTel.Machines[i]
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
