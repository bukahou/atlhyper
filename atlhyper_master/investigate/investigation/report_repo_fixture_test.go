// 库里的调查报告：测试用的仓库
package investigation

import (
	"context"

	"AtlHyper/atlhyper_master/store/database"
)

// perIncidentReports 按事件号给调查记录
type perIncidentReports struct {
	historyReportRepo
	of map[string][]*database.AIReport
}

func (p *perIncidentReports) ListByIncident(_ context.Context, id string) ([]*database.AIReport, error) {
	return p.of[id], nil
}

type captureReportRepo struct {
	database.AIReportRepository
	saved []*database.AIReport
}

func (c *captureReportRepo) ListByIncident(context.Context, string) ([]*database.AIReport, error) {
	return nil, nil
}

func (c *captureReportRepo) Create(_ context.Context, r *database.AIReport) error {
	c.saved = append(c.saved, r)
	return nil
}

func (c *captureReportRepo) CreateIfIncident(ctx context.Context, rep *database.AIReport, _ database.IncidentMark) (bool, error) {
	return true, c.Create(ctx, rep)
}

// historyReportRepo 已有一份上一次的深度分析报告；新存的报告记下并给编号
type historyReportRepo struct {
	captureReportRepo
	earlier []*database.AIReport
}

func (h *historyReportRepo) Create(ctx context.Context, r *database.AIReport) error {
	r.ID = 100 + int64(len(h.saved))
	return h.captureReportRepo.Create(ctx, r)
}

func (h *historyReportRepo) ListByIncident(context.Context, string) ([]*database.AIReport, error) {
	return h.earlier, nil
}

func (h *historyReportRepo) CreateIfIncident(ctx context.Context, rep *database.AIReport, _ database.IncidentMark) (bool, error) {
	return true, h.Create(ctx, rep)
}

// reportsByIncident 各起事件各自的调查记录
type reportsByIncident struct {
	captureReportRepo
	runs map[string][]*database.AIReport
}

func (r *reportsByIncident) ListByIncident(_ context.Context, id string) ([]*database.AIReport, error) {
	return r.runs[id], nil
}
