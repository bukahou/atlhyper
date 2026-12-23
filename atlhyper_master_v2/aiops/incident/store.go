// atlhyper_master_v2/aiops/incident/store.go
// 事件存储: 封装 Repository，提供事件的查询；事件变化的落库见 transition.go
package incident

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
)

var log = logger.Module("AIOps.Incident")

// Store 事件存储
type Store struct {
	repo database.AIOpsIncidentRepository

	// 复发日志（见 recurrence.go）；nil = 不记
	journal database.RecurrenceJournal

	// 写入的重试队列（见 write_queue.go）。writeMu 谁在写：排队、执行、发出都拿着它，写库期间一直不放；
	// stateMu 只护下面几项的读写，拿着它不写库。先拿 writeMu 再拿 stateMu
	writeMu    sync.Mutex
	stateMu    sync.Mutex
	pending    []queuedStep
	now        func() time.Time // 可替换的时钟，测试用
	metrics    writeMetrics     // 见 write_metrics.go
	retryAfter time.Time        // 上次暂时性失败后，到这个时刻之前不再尝试写库；只在拿着 writeMu 时读写
}

// NewStore 创建事件存储
func NewStore(repo database.AIOpsIncidentRepository) *Store {
	return &Store{repo: repo, now: time.Now}
}

// GetIncident 获取事件详情：没有这起事件为 nil, nil。
// 成员、时间线、证据有一样读不出就整个返回错误：恢复没有、活动多久、影响几个都从它们算，缺一样就会说错
func (s *Store) GetIncident(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error) {
	inc, err := s.repo.GetByID(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("读事件 %s: %w", incidentID, err)
	}
	if inc == nil {
		return nil, nil
	}
	entities, err := s.repo.GetEntities(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("读事件 %s 的成员: %w", incidentID, err)
	}
	timeline, err := s.repo.GetTimeline(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("读事件 %s 的时间线: %w", incidentID, err)
	}
	signals, err := s.repo.GetSignals(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("读事件 %s 的证据: %w", incidentID, err)
	}

	detail := &aiops.IncidentDetail{
		Incident: toAIOpsIncident(inc),
		Entities: toAIOpsEntities(entities),
		Timeline: toAIOpsTimeline(timeline),
	}
	detail.IncidentEpisodes = ActivityOf(detail.Incident, timeline, time.Now())
	detail.Segments = SegmentsOf(detail.Incident, timeline)
	detail.RecurRule, detail.RecurWithinSeconds = detail.Incident.RecurRule(), model.IncidentRecurWithinSeconds
	recoveredAt, recovered := ActiveWindow(timeline)
	detail.Observation = aiops.ObservationOf(detail.Incident, recoveredAt, recovered)
	detail.Evidence = BuildEvidence(signals)
	detail.Headline = BuildHeadline(detail.Evidence, len(detail.Entities))
	detail.EvidenceStatus = BuildEvidenceStatus(detail.Evidence, detail.Timeline)
	detail.TimelineView = BuildTimelineView(detail.Timeline)
	if detail.RiskBasis == aiops.RiskBasisSeverity {
		// 条件与自带检测的事件：时间线里的「风险 N」是按严重度换算的常数，不当风险写
		for i := range detail.TimelineView {
			detail.TimelineView[i].Risk = nil
		}
	}
	detail.Members = baseMembers(detail.Entities, sourceOf(inc.RootCause, entities, signals))
	s.annotateDetailLinks(ctx, detail)
	s.annotateImpacts(ctx, detail)
	s.withNeighbors(ctx, detail, inc.PreviousIncidentID)
	if inc.CoGroupID != "" {
		detail.CoGroup = s.coGroupOf(ctx, inc.ID, inc.CoGroupID, s.coGroupRows(ctx, inc.CoGroupID), true)
	}
	return detail, nil
}

// withNeighbors 恢复后稳定够久又出问题时前后另开的那一起：这一起接在谁后面（库里记的前一起）、后面另开了谁（按前一起反查）。
// 读不到时那一边为空（只留日志）；前一起已被清理（保留期满删除）时同样为空
func (s *Store) withNeighbors(ctx context.Context, detail *aiops.IncidentDetail, previousID string) {
	if previousID != "" {
		prev, err := s.repo.GetByID(ctx, previousID)
		if err != nil {
			log.Warn("读前一起事件失败", "id", detail.ID, "previous", previousID, "err", err)
		}
		if prev != nil {
			detail.Previous = neighborOf(prev, detail.StartedAt)
		}
	}
	next, err := s.repo.GetFollowing(ctx, detail.ID)
	if err != nil {
		log.Warn("读后一起事件失败", "id", detail.ID, "err", err)
	}
	if next == nil {
		return
	}
	detail.Next = neighborOf(next, time.Time{})
	if ended := anomalyEnd(detail.Incident); ended != nil {
		gap := int64(next.StartedAt.Sub(*ended) / time.Second)
		detail.Next.GapSeconds = &gap
	}
}

// neighborOf 前后相接的一起：编号、开始、异常结束（还在异常中为 nil）；followingStart 非零时（它是前一起）算到这一起开始稳定了多久
func neighborOf(row *database.AIOpsIncident, followingStart time.Time) *aiops.IncidentNeighbor {
	n := &aiops.IncidentNeighbor{ID: row.ID, StartedAt: row.StartedAt, EndedAt: anomalyEnd(toAIOpsIncident(row))}
	if n.EndedAt != nil && !followingStart.IsZero() {
		gap := int64(followingStart.Sub(*n.EndedAt) / time.Second)
		n.GapSeconds = &gap
	}
	return n
}

// anomalyEnd 异常结束（最后一次进入恢复观察）的时刻：已不在异常中且记了时长时 = 开始 + 时长；还在异常中、
// 因失联关闭（时长算到关闭那一刻，不知道何时结束）为 nil
func anomalyEnd(inc aiops.Incident) *time.Time {
	if !inc.Recovery().Recovered || inc.DurationS <= 0 {
		return nil
	}
	end := inc.StartedAt.Add(time.Duration(inc.DurationS) * time.Second)
	return &end
}

// sourceOf 事件的源头（见 Source）：候选是实体表里的成员
func sourceOf(rootCause string, entities []*database.AIOpsIncidentEntity, signals []*database.AIOpsIncidentSignal) string {
	members := make(map[string]bool, len(entities))
	for _, e := range entities {
		members[e.EntityKey] = true
	}
	return Source(rootCause, SignalOnsets(signals, members))
}

// baseMembers 成员的基础信息（来自实体表）；source 标为源头。当前状态由查询层按快照补上
func baseMembers(entities []*aiops.IncidentEntity, source string) []aiops.IncidentMember {
	members := make([]aiops.IncidentMember, 0, len(entities))
	for _, e := range entities {
		members = append(members, aiops.IncidentMember{
			EntityKey: e.EntityKey, EntityType: e.EntityType, Namespace: e.Namespace, Name: e.Name,
			// 风险按 0–100 给前端（契约「风险一律 0–100」）；实体表里存的是 0–1
			Role: e.Role, RFinal: math.Round(e.RFinal * 100), IsLead: e.EntityKey == source,
		})
	}
	return members
}

// OpenIncidents 没关闭的事件（警告 / 事件中 / 恢复观察中），按最近活动倒序，与事件列表同一个顺序。
// 只读这些行本身（不数总数、不补关联与分段）：启动时据此把还在进行的事件放回内存，读失败要报出来，不能当成「没有」
func (s *Store) OpenIncidents(ctx context.Context) ([]*aiops.Incident, error) {
	rows, err := s.repo.List(ctx, database.AIOpsIncidentQueryOpts{Open: true})
	if err != nil {
		return nil, err
	}
	out := make([]*aiops.Incident, len(rows))
	for i, row := range rows {
		v := toAIOpsIncident(row)
		out[i] = &v
	}
	return out, nil
}

// GetIncidents 查询事件列表
func (s *Store) GetIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	dbOpts := database.AIOpsIncidentQueryOpts{
		ClusterID: opts.ClusterID,
		State:     opts.State,
		Severity:  opts.Severity,
		From:      opts.From,
		To:        opts.To,
		Limit:     opts.Limit,
		Offset:    opts.Offset,

		ExcludeLinked: opts.Grouped,
		Phase:         opts.Phase,
		Unowned:       opts.Unowned,
		Expected:      opts.Expected,

		PostmortemPending:            opts.PostmortemPending,
		PostmortemPendingStatuses:    opts.PostmortemPendingStatuses,
		PostmortemRequiredSeverities: opts.PostmortemRequiredSeverities,
		ExcludeSubjectNamespaces:     opts.ExcludeSubjectNamespaces,
	}

	incidents, err := s.repo.List(ctx, dbOpts)
	if err != nil {
		return nil, 0, err
	}

	total, err := s.repo.Count(ctx, dbOpts)
	if err != nil {
		return nil, 0, err
	}

	result := make([]*aiops.Incident, len(incidents))
	for i, inc := range incidents {
		v := toAIOpsIncident(inc)
		result[i] = &v
	}
	s.annotateLinks(ctx, opts.ClusterID, result, opts.Grouped)
	s.annotateCoGroups(ctx, incidents, result, opts.Grouped)
	s.withActivity(ctx, result, time.Now())

	return result, total, nil
}

// ==================== 类型转换 ====================

func toAIOpsIncident(inc *database.AIOpsIncident) aiops.Incident {
	subjectNamespace, subjectType, subjectName := aiops.SplitEntityKey(inc.Subject)
	return aiops.Incident{
		Impacted:         []aiops.IncidentLinkRef{},
		ID:               inc.ID,
		ClusterID:        inc.ClusterID,
		State:            aiops.EntityState(inc.State),
		Severity:         inc.Severity,
		Subject:          inc.Subject,
		SubjectType:      subjectType,
		SubjectNamespace: subjectNamespace,
		SubjectName:      subjectName,
		RootCause:        inc.RootCause,
		PeakRisk:         inc.PeakRisk,
		StartedAt:        inc.StartedAt,
		EscalatedAt:      inc.EscalatedAt,
		ResolvedAt:       inc.ResolvedAt,
		CloseReason:      inc.CloseReason,
		DurationS:        inc.DurationS,
		Recurrence:       inc.Recurrence,
		Summary:          inc.Summary,
		CreatedAt:        inc.CreatedAt,
		Source:           inc.Source,
		ConditionID:      inc.ConditionID,
		Detector:         detectorOf(inc),
		RiskBasis:        aiops.RiskBasisOf(inc.Source),
		Expected:         expectedOf(inc),
	}
}

// expectedOf 计划内开的事件；不是为 nil
func expectedOf(inc *database.AIOpsIncident) *aiops.IncidentExpected {
	if inc.ExpectedKind == "" {
		return nil
	}
	out := &aiops.IncidentExpected{Kind: inc.ExpectedKind, Label: inc.ExpectedLabel, Ref: inc.ExpectedRef, OverdueAt: inc.ExpectedOverdueAt}
	if inc.ExpectedUntil != nil {
		out.Until = *inc.ExpectedUntil
	}
	if inc.ExpectedKind == aiops.ExpectedKindWindow {
		if id, err := strconv.ParseInt(inc.ExpectedRef, 10, 64); err == nil {
			out.WindowID = &id // 维护时段记下的编号就是那一条的 id（expected.WindowJudge）
		}
	}
	return out
}

// detectorOf 自带检测开立的事件：哪一项、哪个域名；其余来源为 nil
func detectorOf(inc *database.AIOpsIncident) *aiops.IncidentDetector {
	if inc.Source != database.IncidentSourceDetector || inc.DetectorKey == "" {
		return nil
	}
	return &aiops.IncidentDetector{Key: inc.DetectorKey, Target: inc.DetectorTarget}
}

func toAIOpsEntities(entities []*database.AIOpsIncidentEntity) []*aiops.IncidentEntity {
	result := make([]*aiops.IncidentEntity, len(entities))
	for i, e := range entities {
		namespace, _, name := aiops.SplitEntityKey(e.EntityKey)
		result[i] = &aiops.IncidentEntity{
			IncidentID: e.IncidentID,
			EntityKey:  e.EntityKey,
			EntityType: e.EntityType,
			Namespace:  namespace,
			Name:       name,
			RLocal:     e.RLocal,
			RFinal:     e.RFinal,
			Role:       e.Role,
		}
	}
	return result
}

func toAIOpsTimeline(timeline []*database.AIOpsIncidentTimeline) []*aiops.IncidentTimeline {
	result := make([]*aiops.IncidentTimeline, len(timeline))
	for i, t := range timeline {
		result[i] = &aiops.IncidentTimeline{
			ID:         t.ID,
			IncidentID: t.IncidentID,
			Timestamp:  t.Timestamp,
			EventType:  t.EventType,
			EntityKey:  t.EntityKey,
			Detail:     t.Detail,
		}
	}
	return result
}

// displayRisk 时间线文字用界面同款 0-100 刻度（核心层为 [0,1]，约定见 gateway/handler/aiops/scale_risk.go）
func displayRisk(v float64) string {
	return fmt.Sprintf("%.0f", math.Round(v*100))
}

// MemberSignals 事件里每个成员各自的异常指标（直接读信号表，不按信号类型合并）
func (s *Store) MemberSignals(ctx context.Context, incidentID string) ([]aiops.MemberSignal, error) {
	rows, err := s.repo.GetSignals(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("读事件 %s 的成员信号: %w", incidentID, err)
	}
	out := make([]aiops.MemberSignal, 0, len(rows))
	for _, r := range rows {
		out = append(out, aiops.MemberSignal{EntityKey: r.EntityKey, Metric: r.Metric, FirstSeen: r.FirstSeen, LastSeen: r.LastSeen, Hits: r.Hits, MaxScore: r.MaxScore})
	}
	return out, nil
}

// SignalSeen 一个主体的事件里有没有这种信号（指标 + 原因码），最近一次看到在 [from, to] 里
func (s *Store) SignalSeen(ctx context.Context, clusterID, subjectKey, metric, reason string, from, to time.Time) (bool, error) {
	incidents, err := s.repo.ListByEntity(ctx, clusterID, []string{subjectKey}, from)
	if err != nil {
		return false, fmt.Errorf("读主体 %s 近来的事件: %w", subjectKey, err)
	}
	for _, inc := range incidents {
		if inc.Subject != subjectKey {
			continue
		}
		signals, err := s.repo.GetSignals(ctx, inc.ID)
		if err != nil {
			return false, fmt.Errorf("读事件 %s 的信号: %w", inc.ID, err)
		}
		for _, r := range signals {
			if r.Metric == metric && r.Reason == reason && !r.LastSeen.Before(from) && !r.LastSeen.After(to) {
				return true, nil
			}
		}
	}
	return false, nil
}
