package postmortem

import (
	"AtlHyper/model_v3/testtools"
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/common/logger"
)

var log = logger.Module("Postmortem")

// 起草一份最多等多久（含多轮工具调用）
const draftTimeout = 10 * time.Minute

// Service Postmortems 的实现，也订阅事件变化（恢复时补一行、按档位自动起草）
type Service struct {
	repo       database.IncidentPostmortemRepository
	incidents  IncidentReader
	deliveries DeliveryReader
	users      UserReader
	drafter    Drafter      // nil = 起草没有接上
	level      LevelSource  // nil = 不自动起草
	reports    ReportLister // nil = 不判草稿是否过时
	testTools  testtools.List
	now        func() time.Time

	mu       sync.Mutex
	drafting map[string]bool
	sem      chan struct{} // 同时只起草一份（大模型调用按顺序来）

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// Deps 复盘服务的依赖；Drafter、Level、Reports 可选
type Deps struct {
	Reports    ReportLister
	Repo       database.IncidentPostmortemRepository
	Incidents  IncidentReader
	Deliveries DeliveryReader
	Users      UserReader
	Drafter    Drafter
	Level      LevelSource
	// TestTools 测试工具名单：主体在名单命名空间里的事件不自动起草复盘（人照常可以起草）
	TestTools testtools.List
}

// NewPostmortemService 创建复盘服务
func NewPostmortemService(d Deps) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{repo: d.Repo, incidents: d.Incidents, deliveries: d.Deliveries, users: d.Users, drafter: d.Drafter, level: d.Level, reports: d.Reports, testTools: d.TestTools,
		now: time.Now, drafting: map[string]bool{}, sem: make(chan struct{}, 1), ctx: ctx, cancel: cancel}
}

// Stop 取消进行中的起草并等它们结束
func (s *Service) Stop() {
	s.cancel()
	s.wg.Wait()
}

// Get 见 Postmortems
func (s *Service) Get(ctx context.Context, incidentID string) (*model.Postmortem, error) {
	d, row, err := s.load(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	return s.view(ctx, d, row)
}

// Update 见 Postmortems：没有稿或标了不需要的，写了正文就成为待确认的稿
func (s *Service) Update(ctx context.Context, incidentID string, upd model.PostmortemUpdate) (*model.Postmortem, error) {
	if err := upd.Validate(); err != nil {
		return nil, err
	}
	d, row, err := s.load(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	if !ended(d.State) || row.Status == model.PostmortemConfirmed {
		return nil, model.ErrPostmortemState
	}
	if err := s.checkOwners(ctx, upd.ActionItems); err != nil {
		return nil, err
	}
	before := touchedBy(row)
	if err := setContent(row, *upd.Sections, upd.ActionItems); err != nil {
		return nil, err
	}
	row.Edited = row.Edited || touchedBy(row) != before
	row.Status, row.UpdatedAt, row.SkipReason = model.PostmortemDraft, s.now().UTC(), ""
	if err := s.repo.Save(ctx, row); err != nil {
		return nil, fmt.Errorf("保存复盘: %w", err)
	}
	return s.view(ctx, d, row)
}

// Confirm 见 Postmortems：确认时把四个时间存下来
func (s *Service) Confirm(ctx context.Context, incidentID, actor string) (*model.Postmortem, error) {
	d, row, err := s.load(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	if !ended(d.State) || row.Status == model.PostmortemConfirmed {
		return nil, model.ErrPostmortemState
	}
	times, err := s.times(ctx, d)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(times)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC()
	row.Status, row.TimesJSON, row.ConfirmedBy, row.ConfirmedAt, row.UpdatedAt, row.SkipReason = model.PostmortemConfirmed, string(b), actor, now, now, ""
	if err := s.repo.Save(ctx, row); err != nil {
		return nil, fmt.Errorf("保存复盘: %w", err)
	}
	return s.view(ctx, d, row)
}

// Skip 见 Postmortems
func (s *Service) Skip(ctx context.Context, incidentID, actor string) (*model.Postmortem, error) {
	d, row, err := s.load(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	if !ended(d.State) || row.Status == model.PostmortemConfirmed {
		return nil, model.ErrPostmortemState
	}
	row.Status, row.UpdatedAt, row.SkipReason = model.PostmortemSkipped, s.now().UTC(), ""
	if err := s.repo.Save(ctx, row); err != nil {
		return nil, fmt.Errorf("保存复盘: %w", err)
	}
	log.Info("复盘标为不需要", "incident", incidentID, logger.KeyActor, actor)
	return s.view(ctx, d, row)
}

// load 事件详情与复盘记录（没有记录时给推出的默认值，不写库：看严重度；计划内的中断一律不需要，原因是计划内——
// 不记进库里，之后转成正常故障时默认值跟着变回来）
func (s *Service) load(ctx context.Context, incidentID string) (*aiops.IncidentDetail, *database.IncidentPostmortem, error) {
	d, err := s.incidents.GetIncidentDetail(ctx, incidentID)
	if err != nil {
		return nil, nil, err
	}
	if d == nil {
		return nil, nil, model.ErrPostmortemNotFound
	}
	row, err := s.repo.Get(ctx, incidentID)
	if err != nil {
		return nil, nil, fmt.Errorf("读复盘: %w", err)
	}
	if row == nil {
		row = &database.IncidentPostmortem{IncidentID: incidentID, ClusterID: d.ClusterID, Status: model.PostmortemDefaultStatus(d.Severity, d.IsExpected()),
			SectionsJSON: "{}", ItemsJSON: "[]", UpdatedAt: s.now().UTC()}
		if d.IsExpected() {
			row.SkipReason = model.PostmortemSkipExpected
		}
	}
	return d, row, nil
}

func (s *Service) view(ctx context.Context, d *aiops.IncidentDetail, row *database.IncidentPostmortem) (*model.Postmortem, error) {
	out := &model.Postmortem{IncidentID: d.ID, ClusterID: d.ClusterID, Status: row.Status, Required: model.PostmortemRequired(d.Severity, d.IsExpected()),
		Ready: ended(d.State), ActionItems: []model.PostmortemActionItem{}, DraftStaleBy: []string{}, Edited: row.Edited, DraftError: row.DraftError, ConfirmedBy: row.ConfirmedBy,
		UpdatedAt: row.UpdatedAt.UTC().Format(time.RFC3339)}
	out.Sections.Improvements = []string{}
	if g := d.CoGroup; g != nil && !g.Representative {
		out.GroupedWith, out.GroupKind = g.ID, g.Kind
	}
	out.LinkedTo = d.RootIncidentID
	if row.Status == model.PostmortemSkipped && row.SkipReason != "" {
		out.AutoSkipped = model.PostmortemAutoSkipOf(row.SkipReason)
	}
	if err := json.Unmarshal([]byte(row.SectionsJSON), &out.Sections); err != nil {
		return nil, fmt.Errorf("复盘正文: %w", err)
	}
	if out.Sections.Improvements == nil {
		out.Sections.Improvements = []string{}
	}
	if err := json.Unmarshal([]byte(row.ItemsJSON), &out.ActionItems); err != nil {
		return nil, fmt.Errorf("复盘后续事项: %w", err)
	}
	for i := range out.ActionItems {
		out.ActionItems[i].OwnerName = s.ownerName(ctx, out.ActionItems[i].OwnerUserID)
	}
	if row.TimesJSON != "" {
		if err := json.Unmarshal([]byte(row.TimesJSON), &out.Times); err != nil {
			return nil, fmt.Errorf("复盘的四个时间: %w", err)
		}
	} else {
		times, err := s.times(ctx, d)
		if err != nil {
			return nil, err
		}
		out.Times = times
	}
	if !row.DraftedAt.IsZero() {
		out.DraftedBy = &model.PostmortemDraftSource{Model: row.DraftModel, At: row.DraftedAt.UTC().Format(time.RFC3339),
			EvidenceAt: draftAsOf(row).UTC().Format(time.RFC3339), ReportID: row.DraftReportID}
		if row.Status == model.PostmortemDraft {
			out.DraftStaleBy = s.staleBy(ctx, d, row)
			out.DraftStale = len(out.DraftStaleBy) > 0
		}
	}
	if !row.ConfirmedAt.IsZero() {
		out.ConfirmedAt = row.ConfirmedAt.UTC().Format(time.RFC3339)
	}
	s.mu.Lock()
	out.Drafting = s.drafting[d.ID]
	s.mu.Unlock()
	return out, nil
}

// times 现算四个时间（第一次发出通知 = 这起事件最早一条发送成功、要人响应的送达记录；恢复消息不算）
func (s *Service) times(ctx context.Context, d *aiops.IncidentDetail) (model.PostmortemTimes, error) {
	first, err := database.FirstDeliveredAt(ctx, s.deliveries, alert.IncidentFingerprint(d.ID), alert.NeedsResponseKind)
	if err != nil {
		return model.PostmortemTimes{}, fmt.Errorf("读送达记录: %w", err)
	}
	return computeTimes(d, first), nil
}

func (s *Service) checkOwners(ctx context.Context, items []model.PostmortemActionItem) error {
	for i, it := range items {
		if it.OwnerUserID == nil {
			continue
		}
		u, err := s.users.GetByID(ctx, *it.OwnerUserID)
		if err != nil || u == nil {
			return fmt.Errorf("%w：actionItems[%d] 的负责人不存在", model.ErrPostmortemInvalid, i)
		}
	}
	return nil
}

func (s *Service) ownerName(ctx context.Context, id *int64) string {
	if id == nil {
		return ""
	}
	u, err := s.users.GetByID(ctx, *id)
	if err != nil || u == nil {
		return ""
	}
	if u.DisplayName != "" {
		return u.DisplayName
	}
	return u.Username
}

// setContent 正文与后续事项写进记录（负责人的名字不存，读时按 ID 补）
func setContent(row *database.IncidentPostmortem, sections model.PostmortemSections, items []model.PostmortemActionItem) error {
	if sections.Improvements == nil {
		sections.Improvements = []string{}
	}
	if items == nil {
		items = []model.PostmortemActionItem{}
	}
	stored := make([]model.PostmortemActionItem, len(items))
	for i, it := range items {
		it.OwnerName = ""
		stored[i] = it
	}
	sec, err := json.Marshal(sections)
	if err != nil {
		return err
	}
	its, err := json.Marshal(stored)
	if err != nil {
		return err
	}
	row.SectionsJSON, row.ItemsJSON = string(sec), string(its)
	return nil
}

// draftErrorCode 起草失败的原因代码（与 AI 接口、深度分析状态同一套，前端按它出文案）
func draftErrorCode(err error) string {
	return ai.ErrorCode(err)
}

var _ Postmortems = (*Service)(nil)

// draftAsOf 草稿按几点的情况写的；改版前没记的按起草完的时刻
func draftAsOf(row *database.IncidentPostmortem) time.Time {
	if row.DraftEvidenceAt.IsZero() {
		return row.DraftedAt
	}
	return row.DraftEvidenceAt
}

// staleBy 草稿取材料之后事件又有了什么：又有了新的调查（写稿的那几分钟里交上来的也算）、又复发了（同一轮里又出问题也算：
// 恢复那一段与四个时间已经不对）。读不到报告时少一个提示，记日志
func (s *Service) staleBy(ctx context.Context, d *aiops.IncidentDetail, row *database.IncidentPostmortem) []string {
	out := []string{}
	if s.reports != nil {
		reports, err := s.reports.ListByIncident(ctx, d.ID)
		if err != nil {
			log.Warn("读调查报告失败，不判草稿之后有没有新的调查", "incident", d.ID, "err", err)
		} else if newerThanBasis(reports, row) {
			out = append(out, model.PostmortemStaleInvestigation)
		}
	}
	if d.Recurrence > 0 && d.LastActiveAt.After(draftAsOf(row)) {
		out = append(out, model.PostmortemStaleRecurred)
	}
	return out
}

// newerThanBasis 有没有比草稿依据的那一份更新的调查；没记依据（起草时还没有调查、或改版前起草的）时看取材料之后有没有
func newerThanBasis(reports []*database.AIReport, row *database.IncidentPostmortem) bool {
	latest := database.LatestReport(reports, reportRoleAnalysis, func(r *database.AIReport) bool { return r.Findings != "" })
	if latest == nil || latest.ID == row.DraftReportID && row.DraftReportID != 0 {
		return false
	}
	for _, r := range reports {
		if r.ID == row.DraftReportID && row.DraftReportID != 0 {
			return latest.NewerThan(r)
		}
	}
	return latest.CreatedAt.After(draftAsOf(row))
}
