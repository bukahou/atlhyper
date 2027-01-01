package alertcond

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/subject"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// SetProbes 接上探测的最新状态与分桶结果；没接上时探测条件没有读数、回放不了
func (s *Service) SetProbes(p ProbeReader) { s.probes = p }

// SetErrors 接上错误的次数；没接上时错误条件没有读数、回放不了
func (s *Service) SetErrors(e ErrorCounter) { s.errors = e }

// readingViews 一轮里按集群缓存各来源的原料：快照与主体映射、探测状态。
// 同一集群的多条条件只取一次；探测状态只在有条件用到时才取
type readingViews struct {
	ctx    context.Context
	snaps  SnapshotReader
	probes ProbeReader
	errors ErrorCounter
	cache  map[string]*clusterView
}

type clusterView struct {
	snap       *cluster.ClusterSnapshot
	subjects   map[string]string
	probes     []model.ProbeHostStatus
	probesRead bool
}

func (s *Service) newViews(ctx context.Context) *readingViews {
	return &readingViews{ctx: ctx, snaps: s.snaps, probes: s.probes, errors: s.errors, cache: map[string]*clusterView{}}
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
		record := log.Warn
		var failed interface{ ResultCode() string }
		if errors.As(err, &failed) && failed.ResultCode() == command.CodeNotConfigured {
			record = log.Debug // 没有装遥测的集群没有探测结果
		}
		record("读探测状态失败，这一轮探测条件没有数据", "cluster", clusterID, "err", err)
		return nil
	}
	cv.probes = statuses
	return statuses
}

// readings 这条条件对象现在的值（按对象类别取对应来源）
func (v *readingViews) readings(c *model.AlertCondition) []reading {
	cv := v.of(c.ClusterID)
	switch c.Target.Kind {
	case model.ConditionTargetHost:
		return probeReadings(v.probeStatuses(c.ClusterID, cv), cv.snap, c.Target, c.Metric)
	case model.ConditionTargetErrorGroup:
		return v.errorReadings(c)
	}
	return readings(cv.snap, c.Target, c.Metric)
}

// errorReadings 一种错误在指标的时间段里出现的次数（没出现是 0）；读数落在这种错误所属的服务上。数不了时没有读数
func (v *readingViews) errorReadings(c *model.AlertCondition) []reading {
	spec, ok := model.ConditionMetricOf(c.Metric)
	if !ok || spec.WindowSeconds <= 0 || v.errors == nil {
		return nil
	}
	n, ok, err := v.errors.RecentErrorCount(v.ctx, c.ClusterID, c.Target.Name, time.Duration(spec.WindowSeconds)*time.Second)
	if err != nil {
		log.Warn("读错误次数失败，这一轮这条条件没有数据", "condition", c.ID, "err", err)
		return nil
	}
	if !ok {
		return nil
	}
	r := reading{entityKey: aiops.EntityKey("", "error_group", c.Target.Name), kind: "error_group", name: c.Target.Name, value: float64(n.Count), windowed: windowed{covers: time.Duration(spec.WindowSeconds) * time.Second}}
	if n.Service != "" {
		// 错误分组还不分环境：服务实体按这一轮服务清单认环境（只有一个环境时就是它）
		key := aiops.ServiceKeyIndexOf(otelOf(v.of(c.ClusterID).snap)).Key(n.Namespace, n.Service)
		r.entityKey, r.kind, r.namespace, r.name = key, "service", n.Namespace, n.Service
	}
	return []reading{r}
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

// otelOf 快照的 OTel 部分；没有快照时为 nil
func otelOf(snap *cluster.ClusterSnapshot) *cluster.OTelSnapshot {
	if snap == nil {
		return nil
	}
	return snap.OTel
}
