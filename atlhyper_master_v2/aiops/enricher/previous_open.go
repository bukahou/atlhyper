// atlhyper_master_v2/aiops/enricher/previous_open.go
// 上一次没查清的：同一对象上一起已结束事件的调查里「还不确定」的几条，带进这一次的调查上下文
package enricher

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/ai/modeltime"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/truncate"
)

const (
	maxPreviousOpen = 3 // 最多带几条
	// maxPreviousLookups 最近几起已结束的事件里找有调查的那一起（最近的可能归进了一组、没有自己的调查）
	maxPreviousLookups = 3
	// maxPreviousOpenRunes 每条的判断与缺什么各最多多少字
	maxPreviousOpenRunes = 200
)

// previousOpen 上一起的调查留下的「还不确定」
type previousOpen struct {
	incidentID string
	startedAt  time.Time
	reportAt   time.Time
	points     []model.InvestigationPoint // 最多 maxPreviousOpen 条
	total      int
}

// readPreviousOpen 同一对象（历史按主体查到的 historical）在这一起开始之前已结束的事件，从近到远最多看 maxPreviousLookups 起，
// 取第一起有结构化深度分析的那一次调查的「还不确定」；那次没有不确定的、读不到报告、没有这样的事件时为 nil
func (e *Enricher) readPreviousOpen(ctx context.Context, current *database.AIOpsIncident, historical []*database.AIOpsIncident) *previousOpen {
	if e.reportRepo == nil {
		return nil
	}
	var ended []*database.AIOpsIncident
	for _, h := range historical {
		if h.ResolvedAt != nil && h.StartedAt.Before(current.StartedAt) {
			ended = append(ended, h)
		}
	}
	slices.SortStableFunc(ended, func(a, b *database.AIOpsIncident) int { return b.StartedAt.Compare(a.StartedAt) })
	for _, h := range ended[:min(len(ended), maxPreviousLookups)] {
		reports, err := e.reportRepo.ListByIncident(ctx, h.ID)
		if err != nil {
			log.Warn("读上一起事件的调查失败，上下文里不带上一次没查清的", "incident", current.ID, "previous", h.ID, "err", err)
			return nil
		}
		for _, r := range reports { // 按时间倒序：第一条就是最近的
			if r.Role != ai.RoleAnalysis || r.Findings == "" {
				continue
			}
			var f model.InvestigationFindings
			if err := json.Unmarshal([]byte(r.Findings), &f); err != nil || len(f.Open) == 0 {
				return nil
			}
			return &previousOpen{incidentID: h.ID, startedAt: h.StartedAt, reportAt: r.CreatedAt,
				points: f.Open[:min(len(f.Open), maxPreviousOpen)], total: len(f.Open)}
		}
	}
	return nil
}

// render 上下文里的一节：哪一起、什么时候开始、什么时候查的，每条一行（判断；缺什么、怎么验证）
func (p *previousOpen) render(loc *time.Location) string {
	if p == nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "上一次调查（同一对象的上一起事件 %s，开始 %s，已结束；调查于 %s）留下这几条还不确定",
		p.incidentID, modeltime.Stamp(p.startedAt, loc), modeltime.Stamp(p.reportAt, loc))
	if p.total > len(p.points) {
		fmt.Fprintf(&b, "（共 %d 条，列出前 %d 条）", p.total, len(p.points))
	}
	b.WriteString("：")
	for _, pt := range p.points {
		b.WriteString("\n- " + truncate.Runes(pt.Statement, maxPreviousOpenRunes, "…"))
		if pt.Basis != "" {
			b.WriteString("；" + truncate.Runes(pt.Basis, maxPreviousOpenRunes, "…"))
		}
	}
	return b.String()
}
