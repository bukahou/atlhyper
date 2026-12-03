package alertcond

import (
	"context"

	"AtlHyper/atlhyper_master_v2/aiops/subject"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// SetProbes 接上探测的最新状态与分桶结果；没接上时探测条件没有读数、回放不了
func (s *Service) SetProbes(p ProbeReader) { s.probes = p }

// readingViews 一轮里按集群缓存各来源的原料：快照与主体映射、探测状态。
// 同一集群的多条条件只取一次；探测状态只在有条件用到时才取
type readingViews struct {
	ctx    context.Context
	snaps  SnapshotReader
	probes ProbeReader
	cache  map[string]*clusterView
}

type clusterView struct {
	snap       *cluster.ClusterSnapshot
	subjects   map[string]string
	probes     []model.ProbeHostStatus
	probesRead bool
}

func (s *Service) newViews(ctx context.Context) *readingViews {
	return &readingViews{ctx: ctx, snaps: s.snaps, probes: s.probes, cache: map[string]*clusterView{}}
}

func (v *readingViews) of(clusterID string) *clusterView {
	if cv, ok := v.cache[clusterID]; ok {
		return cv
	}
	cv := &clusterView{}
	snap, err := v.snaps.GetSnapshot(clusterID)
	if err != nil {
		log.Warn("读快照失败，这一轮条件没有数据", "cluster", clusterID, "err", err)
	} else if snap != nil {
		cv.snap, cv.subjects = snap, subject.ResolveSubjects(snap)
	}
	v.cache[clusterID] = cv
	return cv
}

// probeStatuses 这个集群各域名的探测状态；读失败时这一轮探测条件没有读数（既不算过线也不算恢复）
func (v *readingViews) probeStatuses(clusterID string, cv *clusterView) []model.ProbeHostStatus {
	if cv.probesRead || v.probes == nil {
		return cv.probes
	}
	cv.probesRead = true
	statuses, err := v.probes.ProbeStatuses(v.ctx, clusterID)
	if err != nil {
		log.Warn("读探测状态失败，这一轮探测条件没有数据", "cluster", clusterID, "err", err)
		return nil
	}
	cv.probes = statuses
	return statuses
}

// readings 这条条件对象现在的值（按对象类别取对应来源）
func (v *readingViews) readings(c *model.AlertCondition) []reading {
	cv := v.of(c.ClusterID)
	if c.Target.Kind == model.ConditionTargetHost {
		return probeReadings(v.probeStatuses(c.ClusterID, cv), cv.snap, c.Target, c.Metric)
	}
	return readings(cv.snap, c.Target, c.Metric)
}

// verdict 这条条件现在的判断（事件主体 = 最过线对象所属的工作负载，或对象自身）
func (v *readingViews) verdict(c *model.AlertCondition) verdict {
	rs := v.readings(c)
	out := judge(c.Op, c.Threshold.Value, rs)
	out.matched = len(rs)
	if out.has {
		out.subjectKey = out.worst.entityKey
		if sub, ok := v.of(c.ClusterID).subjects[out.worst.entityKey]; ok && sub != "" {
			out.subjectKey = sub
		}
	}
	return out
}
