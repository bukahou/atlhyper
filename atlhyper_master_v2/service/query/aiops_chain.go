// aiops_chain.go 事件的故障链：按时间轴取各环的历史曲线、证据、变更与入口检查。

package query

import (
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service/query/chain"
	"AtlHyper/model_v3/cluster"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

// GetIncidentChain 一起事件的故障链：成员一环一行，配上各自的曲线（快照盖得住时间轴时用快照，否则按时间轴经 Agent 另取）与开始出问题的时刻。
// 没有这起事件返回 ErrIncidentNotFound；快照读不到时照样给出各环，只是都没有曲线
func (q *AIOpsQuery) GetIncidentChain(ctx context.Context, incidentID string, now time.Time) (*model.IncidentChain, error) {
	c, _, _, err := q.incidentChain(ctx, incidentID, now, true, true)
	return c, err
}

// GetLaneEvidence 故障链一环（按实体键）的证据；事件没有返回 ErrIncidentNotFound，链里没有这一环返回 ErrLaneNotFound。
// access 是调用人的权限：有 ai.analyze 时「为什么说是它」优先用调查里关于这个实体的结论，对不上再用规则；
// 内容级的节（日志正文、剖析）没有对应权限时不取、只给锁住的标题
func (q *AIOpsQuery) GetLaneEvidence(ctx context.Context, incidentID, entityKey string, now time.Time, access model.EvidenceAccess) (*model.LaneEvidence, error) {
	// 证据只用这一环的种类、实体、角色、标记与时延（来自信号与快照），不取 Pod 曲线与变更；
	// 外部一环的起点、角色来自探测，取它时连探测一起取（与整条链同一份查询）
	_, typ, _ := aiops.SplitEntityKey(entityKey)
	c, snap, clusterID, err := q.incidentChain(ctx, incidentID, now, false, typ == "external")
	if err != nil {
		return nil, err
	}
	for i := range c.Lanes {
		if c.Lanes[i].Entity.Key != entityKey {
			continue
		}
		lane := &c.Lanes[i]
		ev := chain.EvidenceWithRecorded(lane, snap, c.Window, q.recordedK8sEvents(ctx, incidentID, lane))
		q.moreEvidence(ctx, ev, c, lane, snap, clusterID, now, access)
		if lane.Type == "service" {
			q.traceEvidence(ctx, ev, incidentID, lane, snap, now)
		}
		if access.Allowed(model.EvidencePermInvestigation) {
			inv, err := q.GetIncidentInvestigation(ctx, incidentID, nil) // 只用结论，不用步骤
			if err != nil {
				// 证据本身照给：「为什么」退回规则，读不到调查的原因记日志
				chainLog.Warn("读调查结论失败，「为什么」用规则", "incident", incidentID, "err", err)
			} else if inv.Status == model.InvestigationDone && inv.Structured {
				why, held := chain.InvestigationWhy(entityKey, inv.Findings)
				if why != nil {
					ev.Why = why
				}
				ev.InvestigationHeld = held
			}
		}
		return ev, nil
	}
	return nil, model.ErrLaneNotFound
}

// recordedK8sEvents Pod 一环要用的、事件进行期间记下的 K8s 事件（快照里已经没有时读它）；别的种类不读库
func (q *AIOpsQuery) recordedK8sEvents(ctx context.Context, incidentID string, lane *model.ChainLane) []aiops.IncidentK8sEvent {
	if lane.Type != "pod" || q.aiopsEngine == nil {
		return nil
	}
	if lane.Linked != nil && lane.Linked.IncidentID != "" { // 受影响 / 源头那一行：那一起记下的
		incidentID = lane.Linked.IncidentID
	}
	return q.aiopsEngine.IncidentK8sEvents(ctx, incidentID)
}

// incidentChain 组装故障链，连同用到的快照（读不到为 nil）与事件所在的集群。
// full 为假时只排环、定角色与时延：不经 Agent 取 Pod 曲线、不取变更（取一环证据时用，点一环不再把整条链重算一遍）；
// probes 为假时外部一行不取探测（没有起点）
func (q *AIOpsQuery) incidentChain(ctx context.Context, incidentID string, now time.Time, full, probes bool) (*model.IncidentChain, *cluster.ClusterSnapshot, string, error) {
	if q.aiopsEngine == nil {
		return nil, nil, "", model.ErrIncidentNotFound
	}
	detail, err := q.aiopsEngine.GetIncidentDetail(ctx, incidentID)
	if err != nil {
		return nil, nil, "", err
	}
	if detail == nil {
		return nil, nil, "", model.ErrIncidentNotFound
	}
	signals, err := q.aiopsEngine.GetIncidentSignals(ctx, incidentID)
	if err != nil {
		return nil, nil, "", err
	}
	// 复发过的只看这一轮：时间轴、各环起点、变更与作业都从这一轮的起点算
	detail, signals = chain.CurrentRound(detail, signals)
	// 链上各处（角色、时延、运行时与外部行、变更结论）用同一个源头
	detail, disagree := chain.SourceDetail(detail, signals)
	detail = chain.GroupDetail(detail) // 合成一件的另外几起也画在这条链上
	// 源头 / 受影响的那几起按各自根因信号开始变坏的时刻画（与本事件各环同一种时刻）
	detail = chain.WithLinkedOnsets(ctx, detail, q.aiopsEngine.GetIncidentSignals)
	detail = chain.WithLinkedSegments(ctx, detail, q.aiopsEngine.IncidentSegments)
	var snap *cluster.ClusterSnapshot
	if q.store != nil {
		if s, err := q.store.GetSnapshot(detail.ClusterID); err == nil {
			snap = s
		}
	}
	hosts := q.probeConditionHosts(ctx, detail)
	var probeSeries chain.ProbeSeriesReader
	if probes {
		probeSeries = q.probeSeries
	}
	if !full {
		c := chain.Build(ctx, detail, signals, snap, nil, now)
		chain.PreferHosts(c, snap, hosts)
		chain.WithHistory(ctx, c, detail, q.history, snap, now) // 依赖行按那一段的调用关系挑，取证据时要与整条链同一组（同一份缓存）
		chain.WithExternal(ctx, c, detail, signals, probeSeries, now)
		chain.WithRuntime(ctx, c, detail, signals, nil, now)
		chain.WithLinked(ctx, c, detail, signals, nil, snap, now) // 只排行，不取曲线（取证据时要找得到这几行）
		chain.WithBlamed(c, detail)
		chain.MarkEmpty(c, detail)
		c.RootDisagreement = disagree
		return c, snap, detail.ClusterID, nil
	}
	c := chain.Build(ctx, detail, signals, snap, q.podSeries, now)
	c.RootDisagreement = disagree
	chain.PreferHosts(c, snap, hosts)
	if st := chain.WithHistory(ctx, c, detail, q.history, snap, now); st.Asks > 0 {
		chainLog.Info("故障链按时间轴取历史曲线", "incident", detail.ID, "asks", st.Asks, "elapsed", st.Elapsed, "window", c.Window.From+"/"+c.Window.To)
	}
	chain.WithExternal(ctx, c, detail, signals, probeSeries, now) // 没有探测来源时只排出这一行（与取证据时的链一致）
	chain.WithRuntime(ctx, c, detail, signals, q.runtime, now)
	chain.WithLinked(ctx, c, detail, signals, q.history, snap, now)
	chain.WithBlamed(c, detail)
	chain.MarkEmpty(c, detail)
	q.withChainChanges(ctx, c, detail, signals, snap, hosts)
	chain.WithBrief(c, detail, q.chainLines(ctx, detail, signals))
	chain.WithNICDropsNear(c, detail, snap, q.nicDropRows(ctx, detail.ClusterID))
	detail.ExpectedRelease = q.expectedRelease(ctx, detail)
	chain.WithSpread(c, detail, chain.SpreadFacts{Notified: q.firstNotified(ctx, incidentID), Signals: signals, Now: now})
	return c, snap, detail.ClusterID, nil
}

// firstNotified 第一条要人处理的通知送出的时刻；没有、读不到为零值
func (q *AIOpsQuery) firstNotified(ctx context.Context, incidentID string) time.Time {
	if q.deliveries == nil {
		return time.Time{}
	}
	at, err := database.FirstDeliveredAt(ctx, q.deliveries, alert.IncidentFingerprint(incidentID), alert.NeedsResponseKind)
	if err != nil {
		chainLog.Warn("读事件的送达记录失败，时间轴上不标通知", "incident", incidentID, "err", err)
	}
	return at
}

// probeConditionHosts 开立或并入这起事件的「从外面探测」条件与自带检测（从外面打不开、证书快到期）盯的域名（按域名排）；
// 条件已删掉、或读不到条件表时只有自带检测的
func (q *AIOpsQuery) probeConditionHosts(ctx context.Context, detail *aiops.IncidentDetail) []string {
	ids := matchedConditionIDs(detail)
	detected := map[string]bool{} // 自带检测盯的域名（库里就有，不查条件表）
	if detail.Detector != nil && detail.Detector.Target != "" {
		detected[detail.Detector.Target] = true
	}
	for _, e := range detail.Timeline {
		var d aiops.ConditionMatchDetail
		if e == nil || e.EventType != aiops.TimelineConditionMatched || json.Unmarshal([]byte(e.Detail), &d) != nil {
			continue
		}
		if d.DetectorKey != "" && d.Target != "" {
			detected[d.Target] = true
		}
	}
	hosts := slices.Collect(maps.Keys(detected))
	if len(ids) == 0 || q.conditions == nil {
		sort.Strings(hosts)
		return hosts
	}
	rows, err := q.conditions.List(ctx, detail.ClusterID)
	if err != nil {
		chainLog.Warn("读告警条件失败，入口一环只按自带检测的域名取", "incident", detail.ID, "err", err)
		sort.Strings(hosts)
		return hosts
	}
	for _, r := range rows {
		var target model.ConditionTarget
		if !ids[r.ID] || json.Unmarshal([]byte(r.TargetJSON), &target) != nil || target.Kind != model.ConditionTargetHost || target.Name == "" || detected[target.Name] {
			continue
		}
		hosts = append(hosts, target.Name)
	}
	sort.Strings(hosts)
	return hosts
}

// changeLister 变更时间线（ChangeQuery 满足）
type changeLister interface {
	ListChanges(ctx context.Context, in model.ChangeListQuery) (*model.ChangeListResponse, error)
}

// withChainChanges 取事件（复发过的是这一轮）开始前 24 小时到时间轴终点的变更，交给故障链（读不到时这一块为空，不影响链本身；不带操作人）。
// 入口事件（主体是入口，或 probeHosts 非空）路径上组件的变更也算有关（在 WithChanges 之前并进有关的对象，开始前不久的也列得出）
func (q *AIOpsQuery) withChainChanges(ctx context.Context, c *model.IncidentChain, detail *aiops.IncidentDetail, signals []aiops.MemberSignal, snap *cluster.ClusterSnapshot, probeHosts []string) {
	if q.changes == nil {
		return
	}
	to, err := time.Parse(time.RFC3339, c.Window.To)
	if err != nil {
		return
	}
	resp, err := q.changes.ListChanges(ctx, model.ChangeListQuery{ClusterID: detail.ClusterID, From: detail.StartedAt.Add(-24 * time.Hour), To: to.Add(time.Minute), Limit: 200})
	if err != nil {
		chainLog.Warn("读故障链的变更失败", "incident", detail.ID, "err", err)
		return
	}
	var rootOnset *time.Time
	for _, s := range signals {
		if s.EntityKey == detail.RootCause && (rootOnset == nil || s.FirstSeen.Before(*rootOnset)) {
			t := s.FirstSeen
			rootOnset = &t
		}
	}
	rootNS := chain.RootNamespace(detail.RootCause, snap)
	related := chain.RelatedKeys(c, detail.Subject, snap)
	chain.AddSettingKeys(related, detail.ConditionID, detail.Detector)
	var entryReasons map[string]model.Phrase
	if q.entryPaths != nil {
		entryReasons = q.entryPaths.ForIncident(ctx, detail.ClusterID, detail.Subject, probeHosts, snap).RelatedReasons()
		for k := range entryReasons {
			related[k] = true
		}
	}
	chain.WithChanges(c, resp.Items, rootOnset, detail.StartedAt, rootNS, q.startedAt, related, chain.SubjectKeys(detail.Subject, snap))
	if resp.RecordedSince != nil {
		if watched, err := time.Parse(time.RFC3339, *resp.RecordedSince); err == nil {
			chain.WithRecordingStart(c, watched, q.startedAt)
		}
	}
	chain.WithUnrecordedOwners(c, snap)
	chain.WithEntryPath(c, entryReasons)
}
