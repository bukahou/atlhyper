package core

import (
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/shared/subject"
	"AtlHyper/model_v3/cluster"
)

// troubledEntities 实体所属的主体此刻有没有进行中的事件、这一轮从什么时候坏起：坏着的时候学到的不当平时（baseline 的 keeper）
func (e *engine) troubledEntities(clusterID string, snap *cluster.ClusterSnapshot, targets correlator.ServiceTargets) func(entityKey string) (time.Time, bool) {
	since := map[string]time.Time{}
	if e.sm != nil {
		for _, en := range e.sm.ActiveIncidents(clusterID) {
			if en.EpisodeStartedAt != 0 {
				since[en.SubjectKey] = time.Unix(en.EpisodeStartedAt, 0)
			}
		}
	}
	if len(since) == 0 {
		return nil
	}
	subjects := subject.ResolveSubjects(snap)
	return func(entityKey string) (time.Time, bool) {
		key := targets.TargetOf(entityKey) // 链路里另一个名字的服务，事件开在它归属的那一个上
		if s, ok := subjects[key]; ok {
			key = s
		}
		at, ok := since[key]
		return at, ok
	}
}
