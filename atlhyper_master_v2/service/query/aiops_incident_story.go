// atlhyper_master_v2/service/query/aiops_incident_story.go
// 事件页第一屏要的几样：来龙去脉的时刻、计划内的那次发布、原因查到哪一步、图上的告警线、事件与变更排在一起的时间线
package query

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/detect/aiops/expected"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/service/query/chain"
	"AtlHyper/model_v3/cluster"
)

// expectedReleaseBefore 计划内的发布在中断之前多久之内找
const expectedReleaseBefore = 30 * time.Minute

func (q *AIOpsQuery) snapshotOf(clusterID string) *cluster.ClusterSnapshot {
	if q.store == nil {
		return nil
	}
	if s, err := q.store.GetSnapshot(clusterID); err == nil {
		return s
	}
	return nil
}

// momentsOf 补上服务恢复与计划内的那次发布，再归纳成几个时刻（详情与调查结果共用）。
// 服务恢复先看进入恢复观察时记下的，没记下再按快照，都没有写未知
func (q *AIOpsQuery) momentsOf(ctx context.Context, detail *aiops.IncidentDetail) []aiops.IncidentMoment {
	detail.ActualRecovery = aiops.ActualRecoveryOf(detail, q.snapshotOf(detail.ClusterID), q.aiopsEngine.IncidentRecordedRecovery(ctx, detail.ID), time.Now())
	detail.ExpectedRelease = q.expectedRelease(ctx, detail)
	return aiops.MomentsOf(detail)
}

// expectedRelease 计划内的发布：按记下的工作负载在变更记录里找中断开始前最近的那次；读不到、没查到为 nil（页面少写一行）
func (q *AIOpsQuery) expectedRelease(ctx context.Context, detail *aiops.IncidentDetail) *aiops.IncidentRelease {
	x := detail.Expected
	if x == nil || x.Kind != aiops.ExpectedKindRollout || q.changes == nil {
		return nil
	}
	workloads := expected.RolloutWorkloads(x.Ref)
	resp, err := q.changes.ListChanges(ctx, model.ChangeListQuery{ClusterID: detail.ClusterID, From: detail.StartedAt.Add(-expectedReleaseBefore), To: detail.StartedAt.Add(time.Minute),
		Kinds: []string{changes.KindRollout}, Limit: 200})
	if err != nil {
		chainLog.Warn("读计划内的那次发布失败", "incident", detail.ID, "err", err)
		return nil
	}
	for _, it := range resp.Items { // 时间倒序：第一条就是最近的
		at, err := time.Parse(time.RFC3339, it.At)
		if err != nil || !slices.ContainsFunc(workloads, func(key string) bool { return strings.EqualFold(key, it.Entity.Key) }) {
			continue
		}
		from, to := chain.RolloutTags(it.Detail)
		return &aiops.IncidentRelease{At: at, From: from, To: to}
	}
	return nil
}

// codeMomentKinds 错误页来龙去脉的时刻 → 事件页的同一种
var codeMomentKinds = map[string]string{
	model.CodeMomentChanged: aiops.MomentChanged, model.CodeMomentLive: aiops.MomentLive, model.CodeMomentFirstSeen: aiops.MomentFirstSeen,
}

// codeMoments 定位到代码时，在事件自己的几个时刻前加上写那几行的提交、上线与第一次出现（与这一起的开始是同一刻的不另列）
func codeMoments(o *model.InvestigationCodeOrigin, own []aiops.IncidentMoment) []aiops.IncidentMoment {
	if o == nil {
		return own
	}
	out := append([]aiops.IncidentMoment{}, own...)
	for _, m := range codelocate.OriginMoments(o.Origin) {
		at, err := time.Parse(time.RFC3339, m.At)
		if err != nil || m.Kind == model.CodeMomentFirstSeen && nearStart(at, own) {
			continue
		}
		x := aiops.IncidentMoment{Kind: codeMomentKinds[m.Kind], At: at.UTC(), NotAfter: m.Before}
		if c := o.Origin.LastChange; c != nil && m.Kind == model.CodeMomentChanged {
			x.Ref, x.URL = c.Short, c.URL
		}
		out = append(out, x)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// firstSeenNear 第一次出现与事件开始差在这么多以内就当成同一刻：事件要连着几轮异常才开，第一次出错总早一点
const firstSeenNear = 10 * time.Minute

func nearStart(at time.Time, own []aiops.IncidentMoment) bool {
	for _, m := range own {
		if m.Kind == aiops.MomentStarted {
			return at.Sub(m.At).Abs() <= firstSeenNear
		}
	}
	return false
}

// investigationState 原因查到哪一步：没查过 / 正在查 / 没查完 / 查清了 / 没查清
func (q *AIOpsQuery) investigationState(ctx context.Context, incidentID string) (string, error) {
	inv, err := q.GetIncidentInvestigation(ctx, incidentID, nil) // 只用状态，不用步骤
	if err != nil {
		return "", fmt.Errorf("读事件 %s 的原因查到哪一步: %w", incidentID, err)
	}
	if inv.Status == model.InvestigationDone {
		return inv.Conclusion, nil
	}
	return inv.Status, nil
}

// matchedConditionIDs 开立或并入这起事件的告警条件
func matchedConditionIDs(detail *aiops.IncidentDetail) map[string]bool {
	ids := map[string]bool{}
	if detail.Source == database.IncidentSourceCondition && detail.ConditionID != "" {
		ids[detail.ConditionID] = true
	}
	for _, e := range detail.Timeline {
		var d aiops.ConditionMatchDetail
		if e != nil && e.EventType == aiops.TimelineConditionMatched && json.Unmarshal([]byte(e.Detail), &d) == nil && d.ConditionID != "" {
			ids[d.ConditionID] = true
		}
	}
	return ids
}

// lineMetrics 图上画的指标 → 告警条件里的同一个指标（口径一样才画线）
var lineMetrics = map[string]string{
	model.ChainMetricServiceErrorRate: aiops.MetricConditionErrorRate,
	model.ChainMetricServiceP95:       "service.p95",
	model.ChainMetricPodMemoryLimit:   "pod.memory_limit_pct",
	model.ChainMetricNodeMemory:       "node.memory",
}

// chainLines 图上的告警线：开立或并入这起事件的条件在同一个指标上设的线（几条时取最低的，它最先过线）；
// 没有时，系统按固定门槛判的错误率画那个门槛。条件表读不到时按没有条件给
func (q *AIOpsQuery) chainLines(ctx context.Context, detail *aiops.IncidentDetail, signals []aiops.MemberSignal) chain.LineReader {
	return func(metric string) *model.ChainLine {
		var line *model.ChainLine
		if ids := matchedConditionIDs(detail); len(ids) > 0 && q.conditions != nil && lineMetrics[metric] != "" {
			rows, err := q.conditions.List(ctx, detail.ClusterID)
			if err != nil {
				chainLog.Warn("读告警条件失败，图上不画条件的线", "incident", detail.ID, "err", err)
			}
			for _, r := range rows {
				if ids[r.ID] && r.Metric == lineMetrics[metric] && r.Op == model.ConditionOpAbove && (line == nil || r.Threshold < line.Value) {
					line = &model.ChainLine{Value: r.Threshold, Unit: r.Unit, Basis: model.ChainLineCondition}
				}
			}
		}
		if line != nil || metric != model.ChainMetricServiceErrorRate {
			return line
		}
		for _, s := range signals {
			if s.Metric == aiops.MetricAPMHighErrorRate {
				return &model.ChainLine{Value: aiops.HighErrorRatePercent, Unit: model.UnitPercent, Basis: model.ChainLineBuiltin}
			}
		}
		return nil
	}
}
