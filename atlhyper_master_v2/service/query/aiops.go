// atlhyper_master_v2/service/query/aiops.go
// AIOps 查询实现
package query

import (
	"AtlHyper/atlhyper_master_v2/actions"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/service/query/chain"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/cluster"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/alertcond"
	"AtlHyper/atlhyper_master_v2/database"
)

// GetAIOpsClusterRisk 获取集群风险评分，附最近 1 小时每分钟的风险分
func (q *AIOpsQuery) GetAIOpsClusterRisk(ctx context.Context, clusterID string) (*aiops.ClusterRisk, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	current := q.aiopsEngine.GetClusterRisk(clusterID)
	if current == nil {
		return nil, nil
	}
	series, err := q.aiopsEngine.GetClusterRiskSeries(ctx, clusterID, time.Now().Add(-time.Hour))
	if err != nil {
		return nil, err
	}
	out := *current // 引擎返回的是它内部的那份，不改它
	out.Series = series
	return &out, nil
}

// withPostmortemRules 「等复盘」筛选的规则出自复盘模型：没完成的状态、默认要复盘的严重度
func withPostmortemRules(opts aiops.IncidentQueryOpts) aiops.IncidentQueryOpts {
	if opts.PostmortemPending {
		opts.PostmortemPendingStatuses, opts.PostmortemRequiredSeverities = model.PostmortemPendingStatuses, model.PostmortemRequiredFor
	}
	return opts
}

// GetAIOpsIncidentCounts 见 service.QueryAIOps：每种筛选取一行，只用总数
func (q *AIOpsQuery) GetAIOpsIncidentCounts(ctx context.Context, clusterID string, grouped bool) (*aiops.IncidentCounts, error) {
	out := &aiops.IncidentCounts{}
	if q.aiopsEngine == nil {
		return out, nil
	}
	base := aiops.IncidentQueryOpts{ClusterID: clusterID, Grouped: grouped, Limit: 1, Expected: aiops.ExpectedExclude}
	for _, c := range []struct {
		dst *int
		set func(*aiops.IncidentQueryOpts)
	}{
		{&out.All, func(*aiops.IncidentQueryOpts) {}},
		{&out.Active, func(o *aiops.IncidentQueryOpts) { o.Phase = aiops.PhaseActive }},
		{&out.Resolved, func(o *aiops.IncidentQueryOpts) { o.Phase = aiops.PhaseResolved }},
		{&out.Unowned, func(o *aiops.IncidentQueryOpts) { o.Unowned = true }},
		{&out.PostmortemPending, func(o *aiops.IncidentQueryOpts) { o.PostmortemPending = true }},
		{&out.Expected, func(o *aiops.IncidentQueryOpts) { o.Expected = aiops.ExpectedOnly }},
	} {
		opts := base
		c.set(&opts)
		_, total, err := q.aiopsEngine.GetIncidents(ctx, withPostmortemRules(opts))
		if err != nil {
			return nil, fmt.Errorf("统计事件个数: %w", err)
		}
		*c.dst = total
	}
	return out, nil
}

// GetAIOpsIncidents 查询事件列表
func (q *AIOpsQuery) GetAIOpsIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	if q.aiopsEngine == nil {
		return nil, 0, nil
	}
	opts = withPostmortemRules(opts)
	list, total, err := q.aiopsEngine.GetIncidents(ctx, opts)
	if err != nil {
		return nil, 0, err
	}
	if err := q.withConditionNames(ctx, list); err != nil {
		return nil, 0, err
	}
	if err := q.withPostmortems(ctx, list); err != nil {
		return nil, 0, err
	}
	if err := q.withOwners(ctx, list); err != nil {
		return nil, 0, err
	}
	if err := q.withPlansToVerify(ctx, list); err != nil {
		return nil, 0, err
	}
	return list, total, nil
}

// withConditionNames 告警条件开立的事件补上条件的名字（条件表很小，一次读全）；没有接上条件表时不补
func (q *AIOpsQuery) withConditionNames(ctx context.Context, list []*aiops.Incident) error {
	if q.conditions == nil {
		return nil
	}
	need := false
	for _, inc := range list {
		need = need || inc.Source == database.IncidentSourceCondition
	}
	if !need {
		return nil
	}
	rows, err := q.conditions.List(ctx, "")
	if err != nil {
		return fmt.Errorf("读告警条件: %w", err)
	}
	names := make(map[string]string, len(rows))
	for _, r := range rows {
		names[r.ID] = r.Name
	}
	for _, inc := range list {
		if inc.Source == database.IncidentSourceCondition {
			inc.ConditionName = names[inc.ConditionID]
		}
	}
	return nil
}

// withPostmortems 补上复盘状态：有记录用记录的，没有按严重度推默认值；还在进行的事件为空串
func (q *AIOpsQuery) withPostmortems(ctx context.Context, list []*aiops.Incident) error {
	if q.postmortems == nil || len(list) == 0 {
		return nil
	}
	ids := make([]string, 0, len(list))
	for _, inc := range list {
		ids = append(ids, inc.ID)
	}
	statuses, err := q.postmortems.Statuses(ctx, ids)
	if err != nil {
		return fmt.Errorf("读复盘状态: %w", err)
	}
	for _, inc := range list {
		if inc.State != aiops.StateRecovery && inc.State != aiops.StateStable {
			continue
		}
		if st, ok := statuses[inc.ID]; ok {
			inc.PostmortemStatus = st
		} else {
			inc.PostmortemStatus = model.PostmortemDefaultStatus(inc.Severity, inc.IsExpected())
		}
	}
	return nil
}

// withOwners 补上处理人（处理流程的表）；没有接上处理流程时不补
func (q *AIOpsQuery) withOwners(ctx context.Context, list []*aiops.Incident) error {
	if q.owners == nil || len(list) == 0 {
		return nil
	}
	ids := make([]string, len(list))
	for i, inc := range list {
		ids[i] = inc.ID
	}
	ownerships, err := q.owners.Ownerships(ctx, ids)
	if err != nil {
		return fmt.Errorf("读事件的处理人: %w", err)
	}
	now := time.Now()
	var recovered []*aiops.Incident // 没人认领就恢复了的：再看有没有达标的方案
	for _, inc := range list {
		active := inc.State == aiops.StateWarning || inc.State == aiops.StateIncident
		ownership := ownerships[inc.ID]
		inc.OwnerVersion = ownership.Version
		if o := ownership.Owner; o != nil {
			inc.Owner = &aiops.IncidentOwner{UserID: o.UserID, Name: o.Name, ClaimedAt: o.ClaimedAt, Awaiting: o.Awaiting}
			inc.OwnerStatus = aiops.OwnerClaimed
			if o.Awaiting {
				inc.OwnerStatus = aiops.OwnerAwaiting
			}
			continue
		}
		if !active && inc.Recovery().Lost {
			inc.OwnerStatus = aiops.OwnerLostClosed
			continue
		}
		if inc.IsExpected() { // 不通知，也就没有「通知发出去多久了」
			inc.OwnerStatus = aiops.OwnerNotNeeded
			continue
		}
		if !active {
			inc.OwnerStatus = aiops.OwnerSelfRecovered
			recovered = append(recovered, inc)
			continue
		}
		inc.OwnerStatus = aiops.OwnerUnclaimed
		if q.deliveries == nil {
			continue
		}
		first, err := database.FirstDeliveredAt(ctx, q.deliveries, alert.IncidentFingerprint(inc.ID), alert.NeedsResponseKind)
		if err != nil {
			return fmt.Errorf("读事件的送达记录: %w", err)
		}
		if !first.IsZero() {
			w := int64(now.Sub(first).Seconds())
			inc.WaitingSeconds = &w
		}
	}
	return q.withPlanRecovery(ctx, recovered)
}

// withPlanRecovery 没人认领就恢复了的事件里，有达标的方案的改成「按方案恢复」，带上几份、哪些人批准的（按批准先后去重）、有没有 AtlHyper 自己执行的。
// 只算动过对象的方案：抓剖析只读，做成了也不是它让事件恢复的；种类认不出的不算。
// 知道改动执行过、事件在那之后才恢复的才算按方案恢复；都说不清的记成 plan_unclear（与方案详情的三件事同一个判断，actions.FactsOf）
func (q *AIOpsQuery) withPlanRecovery(ctx context.Context, recovered []*aiops.Incident) error {
	if q.plans == nil || len(recovered) == 0 {
		return nil
	}
	ids := make([]string, len(recovered))
	for i, inc := range recovered {
		ids[i] = inc.ID
	}
	rows, err := q.plans.List(ctx, database.ActionPlanQuery{IncidentIDs: ids, Statuses: []string{model.PlanSucceeded}})
	if err != nil {
		return fmt.Errorf("读事件的方案: %w", err)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ApprovedAt.Before(rows[j].ApprovedAt) })
	byIncident := map[string]*aiops.IncidentPlanRecovery{}
	recovery := map[string]aiops.IncidentRecovery{}
	for _, inc := range recovered {
		recovery[inc.ID] = inc.Recovery()
	}
	for _, r := range rows {
		var change model.PlanChange
		if json.Unmarshal([]byte(r.ChangeJSON), &change) != nil || !change.ChangesTarget() {
			continue
		}
		rec := byIncident[r.IncidentID]
		if rec == nil {
			rec = &aiops.IncidentPlanRecovery{ApprovedBy: []string{}}
			byIncident[r.IncidentID] = rec
		}
		rec.Plans++
		steps, err := q.plans.Steps(ctx, r.ID)
		if err != nil {
			return fmt.Errorf("读方案 %s 的步骤: %w", r.ID, err)
		}
		if facts, err := actions.FactsOf(r, steps, recovery[r.IncidentID]); err != nil || facts.Recovery != model.PlanRecoveryAfter {
			rec.Unclear++
		}
		switch {
		case r.ApprovedBy == model.PlanActorSystem:
			rec.Auto = true
		case r.ApprovedBy != "" && !slices.Contains(rec.ApprovedBy, r.ApprovedBy):
			rec.ApprovedBy = append(rec.ApprovedBy, r.ApprovedBy)
		}
	}
	for _, inc := range recovered {
		if rec, ok := byIncident[inc.ID]; ok {
			inc.OwnerStatus, inc.PlanRecovery = aiops.OwnerPlanRecovered, rec
			if rec.Unclear == rec.Plans {
				inc.OwnerStatus = aiops.OwnerPlanUnclear
			}
		}
	}
	return nil
}

// withPlansToVerify 补上各起事件上几份已结束的方案待核实；没接上方案时不补
func (q *AIOpsQuery) withPlansToVerify(ctx context.Context, list []*aiops.Incident) error {
	if q.plans == nil || len(list) == 0 {
		return nil
	}
	byID := map[string]*aiops.Incident{}
	ids := make([]string, 0, len(list))
	for _, inc := range list {
		inc.PlansToVerify = 0
		byID[inc.ID], ids = inc, append(ids, inc.ID)
	}
	rows, err := q.plans.List(ctx, database.ActionPlanQuery{IncidentIDs: ids, ToVerify: true, NotStatuses: model.PlanOpenStatuses})
	if err != nil {
		return fmt.Errorf("读事件上待核实的方案: %w", err)
	}
	for _, r := range rows {
		if inc := byID[r.IncidentID]; inc != nil {
			inc.PlansToVerify++
		}
	}
	return nil
}

// GetAIOpsIncidentDetail 获取事件详情：事件存储给出记录与证据，这里再按当前快照补上成员状态与影响数字
func (q *AIOpsQuery) GetAIOpsIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	detail, err := q.aiopsEngine.GetIncidentDetail(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	if detail != nil {
		if err := q.withOwners(ctx, []*aiops.Incident{&detail.Incident}); err != nil {
			return nil, err
		}
		if err := q.withPlansToVerify(ctx, []*aiops.Incident{&detail.Incident}); err != nil {
			return nil, err
		}
		if err := q.withConditionNames(ctx, []*aiops.Incident{&detail.Incident}); err != nil {
			return nil, err
		}
		if err := q.withPostmortems(ctx, []*aiops.Incident{&detail.Incident}); err != nil {
			return nil, err
		}
	}
	if detail != nil {
		// 快照读不到不影响详情本身：成员状态与影响数字留空
		if snap := q.snapshotOf(detail.ClusterID); snap != nil {
			enrichIncidentDetail(detail, snap)
		}
		detail.Moments = q.momentsOf(ctx, detail)
		state, err := q.investigationState(ctx, incidentID)
		if err != nil {
			return nil, err
		}
		detail.InvestigationState = state
		detail.Verdict = aiops.VerdictOf(detail) // 成员数与影响数字补完之后再选模板
		detail.RootNote = aiops.RootNoteOf(detail)
		detail.Similar = q.similarIncidents(ctx, detail)
	}
	return detail, nil
}

// 「以前出过类似的」：往前看几天、列最近几起
const (
	similarWindowDays = 30
	similarRecent     = 5
)

// similarIncidents 同一主体在这起开始前 similarWindowDays 天里出过的事件（不含这一起与它之后的）；
// 读库失败时为 nil（页面说读不到，不说成以前没出过），详情本身照给
func (q *AIOpsQuery) similarIncidents(ctx context.Context, detail *aiops.IncidentDetail) *aiops.IncidentSimilar {
	patterns, err := q.aiopsEngine.GetIncidentPatterns(ctx, detail.ClusterID, detail.Subject, detail.StartedAt.AddDate(0, 0, -similarWindowDays))
	if err != nil {
		chainLog.Warn("读同一主体的历史事件失败", "incident", detail.ID, "err", err)
		return nil
	}
	var past []*aiops.Incident
	for _, p := range patterns {
		for _, inc := range p.Incidents {
			if inc != nil && inc.ID != detail.ID && inc.StartedAt.Before(detail.StartedAt) {
				past = append(past, inc)
			}
		}
	}
	return similarOf(past, similarWindowDays)
}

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
	// 源头 / 受影响的那几起按各自根因信号开始变坏的时刻画（与本事件各环同一种时刻）
	detail = chain.WithLinkedOnsets(ctx, detail, q.aiopsEngine.GetIncidentSignals)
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
	chain.MarkEmpty(c, detail)
	q.withChainChanges(ctx, c, detail, signals, snap, hosts)
	chain.WithBrief(c, detail, q.chainLines(ctx, detail, signals))
	return c, snap, detail.ClusterID, nil
}

var chainLog = logger.Module("Chain")

// aiopsLog 事件的其余查询：只缺一部分、照样给结果的地方留一条
var aiopsLog = logger.Module("AIOpsQuery")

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
	chain.WithUnrecordedOwners(c, snap)
	chain.WithEntryPath(c, entryReasons)
}

// GetAIOpsIncidentStats 获取事件统计
func (q *AIOpsQuery) GetAIOpsIncidentStats(ctx context.Context, clusterID string, since time.Time) (*aiops.IncidentStats, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	return q.aiopsEngine.GetIncidentStats(ctx, clusterID, since), nil
}

// SummarizeIncident AI 增强：生成事件摘要
func (q *AIOpsQuery) SummarizeIncident(ctx context.Context, incidentID string) (*enricher.SummarizeResponse, error) {
	if q.aiopsAI == nil {
		return nil, fmt.Errorf("AI 增强服务未启用")
	}
	return q.aiopsAI.Summarize(ctx, incidentID)
}

// ==================== AI Report ====================

// ConditionTargetDescriber 告警条件盯的对象（alertcond.Service 满足）
type ConditionTargetDescriber interface {
	DescribeTarget(ctx context.Context, conditionID string) (*model.ConditionTargetView, error)
}

// GetIncidentConditionTarget 条件开的事件：条件盯的对象（内容完整，给谁看由调用方按 traces.read 用 ForReader 裁）；
// 不是条件开的、或没接上条件时为 nil；条件已删除为 Deleted，读不到为 Unavailable
func (q *AIOpsQuery) GetIncidentConditionTarget(ctx context.Context, inc *aiops.Incident) *model.ConditionTargetView {
	if q.targets == nil || inc == nil {
		return nil
	}
	return alertcond.DescribeIncidentTarget(ctx, q.targets, inc.Source, inc.ConditionID)
}

// auditIncidentKinds 审计里对象是事件编号的几类（处理人、复盘、执行 AI 分析）
var auditIncidentKinds = map[string]bool{"incident_owner": true, "incident_postmortem": true, "ai_analysis": true}

// auditPlanKind 审计里对象是方案的一类（执行、留下的对象是方案编号；新建记的是方案要改的对象，查不到方案，照写原样）
const auditPlanKind = "action_plan"

// AuditTargetNames 审计「对象」一栏只记了编号的告警条件、事件与方案 → 条件名（withConditionNames 为假时不给）、事件主体与方案标题；
// 查不到的（条件已删、事件已清理、方案已清理）不在结果里，页面照写编号。一页几十行、编号多有重复，同一个只查一次
func (q *AIOpsQuery) AuditTargetNames(ctx context.Context, targets []database.AuditTarget, withConditionNames bool) map[database.AuditTarget]model.AuditTargetName {
	out := map[database.AuditTarget]model.AuditTargetName{}
	seen := map[database.AuditTarget]bool{}
	for _, t := range targets {
		if seen[t] || t.Name == "" {
			continue
		}
		seen[t] = true
		switch {
		case t.Kind == "alert_condition" && withConditionNames && q.conditions != nil:
			if c, err := q.conditions.Get(ctx, t.Name); err == nil && c != nil {
				out[t] = model.AuditTargetName{Name: c.Name}
			}
		case auditIncidentKinds[t.Kind] && q.aiopsEngine != nil:
			d, err := q.aiopsEngine.GetIncidentDetail(ctx, t.Name)
			if err != nil {
				aiopsLog.Warn("读审计对象里的事件失败，只写编号", "incident", t.Name, "err", err)
			}
			if d != nil {
				name := d.SubjectName
				if d.SubjectNamespace != "" {
					name = d.SubjectNamespace + "/" + d.SubjectName
				}
				out[t] = model.AuditTargetName{Name: name, SubjectType: d.SubjectType}
			}
		case t.Kind == auditPlanKind && t.Namespace == "" && q.planTitles != nil:
			if p, err := q.planTitles.Get(ctx, t.Name); err == nil && p != nil && p.Title != "" {
				out[t] = model.AuditTargetName{Name: p.Title}
			}
		}
	}
	return out
}
