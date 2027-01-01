// 上一次查到哪了：同一对象以前几起的调查（同一种事的带上结论、还差什么、证实与排除过的；不是同一种事的只带「还不确定」），
// 与这起事件早先那次调查，带进这一次的调查上下文 —— 先补上次缺的，不把同样的步骤再走一遍
package investigation

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/incident"
	incidentpkg "AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/modeltime"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/truncate"
)

const (
	maxPreviousOpen  = 3 // 「还不确定」最多带几条
	maxPreviousFound = 3 // 证实的、排除的各最多带几条
	// maxPreviousLookups 最近几起已结束的事件里找有调查的（最近的可能归进了一组、没有自己的调查）
	maxPreviousLookups = 5
	// maxPreviousRunes 每一条最多多少字
	maxPreviousRunes = 200
)

// previousInvestigation 以前的一次调查
type previousInvestigation struct {
	incidentID string
	startedAt  time.Time
	reportAt   time.Time
	// own 就是这起事件自己早先的那次：按几点的情况查的、那之后变了没有（写好的一句）
	own string
	// sameKind 与这一起是同一种事；runs / unresolved 最近几起里同一种事查过几次、其中几次没查清根本原因
	sameKind         bool
	runs, unresolved int
	findings         model.InvestigationFindings
}

// repeats 这一次与它查的是同一件事：带结论与还差什么
func (p *previousInvestigation) repeats() bool { return p != nil && (p.sameKind || p.own != "") }

// matterOf 一起事件是哪一种事（与事件页「反复出现」同一个分法）；没记下的为空串
func matterOf(inc *database.AIOpsIncident) string {
	return incidentpkg.StoredWhat(aiops.EntityState(inc.State), inc.HappenedJSON).Matter()
}

// readPreviousInvestigation 同一对象（历史按主体查到的 historical）在这一起开始之前已结束的事件，从近到远最多看 maxPreviousLookups 起：
// 有同一种事的调查取最近的那次；没有时取最近一次留下「还不确定」的调查。都没有、读不到报告时为 nil
func (src *sources) readPreviousInvestigation(ctx context.Context, current *database.AIOpsIncident, historical []*database.AIOpsIncident) *previousInvestigation {
	if src.reportRepo == nil {
		return nil
	}
	var ended []*database.AIOpsIncident
	for _, h := range historical {
		if h.ResolvedAt != nil && h.StartedAt.Before(current.StartedAt) {
			ended = append(ended, h)
		}
	}
	slices.SortStableFunc(ended, func(a, b *database.AIOpsIncident) int { return b.StartedAt.Compare(a.StartedAt) })
	matter := matterOf(current)
	var latest, same *previousInvestigation
	runs, unresolved := 0, 0
	for _, h := range ended[:min(len(ended), maxPreviousLookups)] {
		sameKind := matter != "" && matterOf(h) == matter
		if latest != nil && !sameKind {
			continue // 不是同一种事的只要最近那一次
		}
		p, err := src.investigationOf(ctx, h)
		if err != nil {
			log.Warn("读上一起事件的调查失败，上下文里不带上一次查到哪了", "incident", current.ID, "previous", h.ID, "err", err)
			return nil
		}
		if p == nil {
			continue
		}
		if latest == nil {
			latest = p
		}
		if !sameKind {
			if matter == "" {
				break // 说不出这一起是哪一种事：只看最近那一次
			}
			continue
		}
		p.sameKind = true
		runs++
		if !rootClear(p.findings) {
			unresolved++
		}
		if same == nil {
			same = p
		}
	}
	switch {
	case same != nil:
		same.runs, same.unresolved = runs, unresolved
		return same
	case latest == nil || len(latest.findings.Open) == 0:
		return nil
	}
	return latest
}

// investigationOf 一起事件的那次调查；它归在一组里、自己没查过时用代表那一起的。没有结构化报告为 nil
func (src *sources) investigationOf(ctx context.Context, inc *database.AIOpsIncident) (*previousInvestigation, error) {
	for _, id := range []string{inc.ID, inc.CoGroupID} {
		if id == "" {
			continue
		}
		reports, err := src.reportRepo.ListByIncident(ctx, id)
		if err != nil {
			return nil, err
		}
		r := database.LatestReport(reports, ai.RoleAnalysis, structured)
		if r == nil {
			continue
		}
		p := &previousInvestigation{incidentID: inc.ID, startedAt: inc.StartedAt, reportAt: r.AsOf()}
		if err := json.Unmarshal([]byte(r.Findings), &p.findings); err != nil {
			return nil, fmt.Errorf("报告 %d 的结论: %w", r.ID, err)
		}
		return p, nil
	}
	return nil, nil
}

// analysisContext 深度分析的上下文：这起事件自己早先查过的，带那一次查到哪了（比以前别的几起更近）；
// 带着处理人说明（note）的重新调查另有一节写上一次的结论，不重复
func (src *sources) analysisContext(ctx context.Context, ev *incidentEvidence, note string) *prompts.IncidentPromptContext {
	if note == "" && src.reportRepo != nil {
		reports, err := src.reportRepo.ListByIncident(ctx, ev.incident.ID)
		if err != nil {
			log.Warn("读这起事件早先的调查失败，上下文里不带", "incident", ev.incident.ID, "err", err)
		}
		if r := database.LatestReport(reports, ai.RoleAnalysis, structured); r != nil {
			p := &previousInvestigation{incidentID: ev.incident.ID, own: asOfNote(r, ev.incident, ev.timeline, ev.location)}
			if json.Unmarshal([]byte(r.Findings), &p.findings) == nil {
				ev.previous = p
			}
		}
	}
	return ev.promptContext(0)
}

// asOfNote 把一份以前的结论写给模型时附的一句：按几点的情况查的；那之后又开始了新的一轮、或事件已恢复的写明，不让它冒充现在的
func asOfNote(rep *database.AIReport, inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline, loc *time.Location) string {
	asOf := rep.AsOf()
	note := "按 " + modeltime.Stamp(asOf, loc) + " 的情况查的"
	round := roundStart(inc, timeline)
	if fromEarlierRound(asOf, round) || rep.Outdated == model.ReportOutdatedRecurred {
		return note + "；那之后事件恢复过、" + modeltime.Stamp(round, loc) + " 又开始了新的一轮：这是上一轮的结论，只供参考，不能当成这一轮的原因"
	}
	if end, ended := incident.ActiveWindow(timeline); recovered(inc) && ((ended && asOf.Before(end)) || rep.Outdated == model.ReportOutdatedRecovered) {
		return note + "；那之后事件已恢复"
	}
	return note
}

func rootClear(f model.InvestigationFindings) bool {
	if f.Causes != nil {
		return f.Causes.Root.Clear
	}
	return f.Confidence >= model.InvestigationWhyMinConfidence
}

// render 上下文里的一节：哪一起、什么时候开始、什么时候查的；同一件事的带结论、还差什么、证实与排除过的，别的只带「还不确定」
func (p *previousInvestigation) render(loc *time.Location) string {
	if p == nil {
		return ""
	}
	if !p.repeats() {
		head := fmt.Sprintf("上一次调查（同一对象的上一起事件 %s，开始 %s，已结束；调查于 %s）留下这几条还不确定",
			p.incidentID, modeltime.Stamp(p.startedAt, loc), modeltime.Stamp(p.reportAt, loc))
		return head + more(len(p.findings.Open), maxPreviousOpen) + "：" + openLines(p.findings.Open, "\n- ")
	}
	var b strings.Builder
	if p.own != "" {
		fmt.Fprintf(&b, "这起事件早先查过一次（%s）：", p.own)
	} else {
		fmt.Fprintf(&b, "同一对象的同一种事，以前最近几起里查过 %d 次，其中 %d 次没查清根本原因。最近一次是事件 %s（开始 %s，已结束；调查于 %s）：",
			p.runs, p.unresolved, p.incidentID, modeltime.Stamp(p.startedAt, loc), modeltime.Stamp(p.reportAt, loc))
	}
	cause, gap := p.causeAndGap()
	b.WriteString("\n- 那次的结论：" + cause)
	if gap != "" {
		b.WriteString("\n- 那次还差：" + truncate.Runes(gap, maxPreviousRunes, "…"))
	}
	if open := p.findings.Open; len(open) > 0 {
		b.WriteString("\n- 那次还不确定" + more(len(open), maxPreviousOpen) + "：" + openLines(open, "\n  · "))
	}
	for _, found := range []struct {
		name   string
		points []model.InvestigationPoint
	}{{"那次证实了", p.findings.Confirmed}, {"那次排除了", p.findings.RuledOut}} {
		if len(found.points) == 0 {
			continue
		}
		b.WriteString("\n- " + found.name + more(len(found.points), maxPreviousFound) + "：")
		for _, pt := range found.points[:min(len(found.points), maxPreviousFound)] {
			b.WriteString("\n  · " + truncate.Runes(pt.Statement, maxPreviousRunes, "…"))
		}
	}
	return b.String()
}

// causeAndGap 那次的原因（带把握）与没查清的还差什么，分开写
func (p *previousInvestigation) causeAndGap() (cause, gap string) {
	f := p.findings
	if f.Causes == nil {
		return report.CauseForModel(f), ""
	}
	c := *f.Causes
	gap, c.Gap = report.TrimSentence(c.Gap), ""
	return fmt.Sprintf("%s（把握：直接原因 %d%%，根本原因 %d%%）", report.TrimSentence(report.CombinedCause(c, prompts.DefaultWritingLanguage)),
		int(math.Round(c.Direct.Confidence*100)), int(math.Round(c.Root.Confidence*100))), gap
}

// more 条数超过列出来的时附的一句；没超过为空串
func more(total, listed int) string {
	if total <= listed {
		return ""
	}
	return fmt.Sprintf("（共 %d 条，列出前 %d 条）", total, listed)
}

// openLines 「还不确定」的几条：判断；缺什么、怎么验证
func openLines(points []model.InvestigationPoint, prefix string) string {
	var b strings.Builder
	for _, pt := range points[:min(len(points), maxPreviousOpen)] {
		b.WriteString(prefix + truncate.Runes(pt.Statement, maxPreviousRunes, "…"))
		if pt.Basis != "" {
			b.WriteString("；" + truncate.Runes(pt.Basis, maxPreviousRunes, "…"))
		}
	}
	return b.String()
}
