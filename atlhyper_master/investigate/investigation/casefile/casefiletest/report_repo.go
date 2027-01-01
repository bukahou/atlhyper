// 库里的调查报告：测试用的仓库
package casefiletest

import (
	"context"

	"AtlHyper/atlhyper_master/store/database"
)

// PerIncidentReports 按事件号给调查记录
type PerIncidentReports struct {
	HistoryReportRepo
	Of map[string][]*database.AIReport
}

func (p *PerIncidentReports) ListByIncident(_ context.Context, id string) ([]*database.AIReport, error) {
	return p.Of[id], nil
}

type CaptureReportRepo struct {
	database.AIReportRepository
	Saved []*database.AIReport
}

func (c *CaptureReportRepo) ListByIncident(context.Context, string) ([]*database.AIReport, error) {
	return nil, nil
}

func (c *CaptureReportRepo) Create(_ context.Context, r *database.AIReport) error {
	c.Saved = append(c.Saved, r)
	return nil
}

func (c *CaptureReportRepo) CreateIfIncident(ctx context.Context, rep *database.AIReport, _ database.IncidentMark) (bool, error) {
	return true, c.Create(ctx, rep)
}

// HistoryReportRepo 已有一份上一次的深度分析报告；新存的报告记下并给编号
type HistoryReportRepo struct {
	CaptureReportRepo
	Earlier []*database.AIReport
}

func (h *HistoryReportRepo) Create(ctx context.Context, r *database.AIReport) error {
	r.ID = 100 + int64(len(h.Saved))
	return h.CaptureReportRepo.Create(ctx, r)
}

func (h *HistoryReportRepo) ListByIncident(context.Context, string) ([]*database.AIReport, error) {
	return h.Earlier, nil
}

func (h *HistoryReportRepo) CreateIfIncident(ctx context.Context, rep *database.AIReport, _ database.IncidentMark) (bool, error) {
	return true, h.Create(ctx, rep)
}

// ReportsByIncident 各起事件各自的调查记录
type ReportsByIncident struct {
	CaptureReportRepo
	Runs map[string][]*database.AIReport
}

func (r *ReportsByIncident) ListByIncident(_ context.Context, id string) ([]*database.AIReport, error) {
	return r.Runs[id], nil
}
