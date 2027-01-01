// atlhyper_master_v2/aiops/enricher/report_causes.go
// 交报告里的原因：直接原因与根本原因两栏的参数说明、逐处检查，收下时拼成的那一段话
package investigation

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// 原因两栏退回时说的栏名（根本原因沿用 SectionRootCause）
const (
	SectionDirectCause = "directCause"
	SectionCauseGap    = "causeGap" // 还差什么
)

// refineCauses 交报告的参数里原因这一栏：两样各写上限与什么时候必填，字段都必给（没有的交空串，⛔ 不做成可不给：strict 下可不给的字段会让语法变大）；
// 后端自己填的几项（查清没有、拼好的那段话、对根本原因的把握）不给模型
func refineCauses(s *jsonschema.Schema) {
	for _, field := range []string{"rootCause", "confidence"} {
		delete(s.Properties, field)
		s.Required = slices.DeleteFunc(s.Required, func(r string) bool { return r == field })
	}
	causes := s.Properties["causes"]
	causes.Types, causes.Type = nil, "object"
	causes.Description += fmt.Sprintf("（把握到 %s 算查清）", clearFrom())
	s.Required = slices.Insert(s.Required, slices.Index(s.Required, "summary")+1, "causes")
	for _, side := range []string{"direct", "root"} {
		p := causes.Properties[side]
		delete(p.Properties, "clear")
		p.Required = slices.DeleteFunc(p.Required, func(r string) bool { return r == "clear" })
		p.Properties["statement"].Description += fmt.Sprintf("（把握到 %s 时必填；不超过 %d 字）", clearFrom(), maxStatement)
	}
	causes.Properties["gap"].Description += fmt.Sprintf("（不超过 %d 字）", maxBasis)
}

// clearFrom 把握到多少算查清（与页面判查清没有同一个门槛）
func clearFrom() string {
	return strconv.FormatFloat(model.InvestigationWhyMinConfidence, 'f', -1, 64)
}

// checkCauses 逐处检查两样原因：把握的范围；查清了的要有那一句，没查清的可以空着、但要写还差什么；两样写成同一句的退回。
// 没给原因这一栏的由参数结构挡下（必给）
func checkCauses(l *issueList, c *model.InvestigationCauses) {
	unclear := false
	for _, side := range []struct {
		section, at string
		cause       model.InvestigationCause
	}{{SectionDirectCause, "causes.direct", c.Direct}, {SectionRootCause, "causes.root", c.Root}} {
		x := side.cause
		if x.Confidence < 0 || x.Confidence > 1 {
			l.add(side.section, side.at+".confidence", toolkit.IssueOutOfRange, "要在 0 到 1 之间", strconv.FormatFloat(x.Confidence, 'g', -1, 64))
			continue
		}
		if x.Confidence < model.InvestigationWhyMinConfidence {
			unclear = true
			l.optionalText(side.section, side.at+".statement", x.Statement, maxStatement)
			continue
		}
		l.text(side.section, side.at+".statement", x.Statement, maxStatement)
	}
	if s := strings.TrimSpace(c.Root.Statement); s != "" && s == strings.TrimSpace(c.Direct.Statement) {
		l.add(SectionRootCause, "causes.root.statement", toolkit.IssueInvalidValue,
			"与直接原因是同一句：根本原因写为什么会有这个直接原因；还不知道就交空串、把握写低，在 gap 里写还差什么", "")
	}
	if unclear {
		l.text(SectionCauseGap, "causes.gap", c.Gap, maxBasis)
	} else {
		l.optionalText(SectionCauseGap, "causes.gap", c.Gap, maxBasis)
	}
}

// optionalText 可以空着的文字：写了就按必填文字的同一套检查
func (l *issueList) optionalText(section, field, v string, n int) {
	if strings.TrimSpace(v) != "" {
		l.text(section, field, v, n)
	}
}

// fillFromCauses 收下报告时由后端补的几项：两样各查清没有、只有一段话的地方用的那段话（按 lang 写）与它的实体、对根本原因的把握
func (r *report) fillFromCauses(lang string) {
	c := r.Causes
	if c == nil {
		return
	}
	c.MarkClear()
	entity := c.Root.EntityKey
	if entity == "" || (!c.Root.Clear && c.Direct.EntityKey != "") {
		entity = c.Direct.EntityKey
	}
	r.RootCause = model.InvestigationRoot{Statement: combinedCause(*c, lang), EntityKey: entity}
	r.Confidence = c.Root.Confidence
}

// causeWords 把两样原因拼成一段话用的说法，按写作语言（wording.Languages 里的都要有）
type causeWords struct{ direct, directUnclear, root, rootUnclear, likely, gap, stop string }

var causeWordsByLanguage = map[string]causeWords{
	"zh": {direct: "直接原因：", directUnclear: "直接原因还不确定", root: "根本原因：", rootUnclear: "根本原因还不确定", likely: "（最可能：%s）", gap: "还差：", stop: "。"},
	"ja": {direct: "直接の原因：", directUnclear: "直接の原因はまだ不明", root: "根本原因：", rootUnclear: "根本原因はまだ不明", likely: "（最も可能性が高いもの：%s）", gap: "足りない情報：", stop: "。"},
	"en": {direct: "Direct cause: ", directUnclear: "Direct cause still uncertain", root: "Root cause: ", rootUnclear: "Root cause still uncertain", likely: " (most likely: %s)", gap: "Still missing: ", stop: ". "},
}

// combinedCause 两样原因写成一段话：存进 rootCause 与旧的根因列，给只认一段话的地方（对外接口、旧的列、再次调查时带的结论）。
// 没查清的照实写还不确定；认不出的语言按默认的写。⛔ 别处不从这段话里再拆出两样（两样在 causes 里）
func combinedCause(c model.InvestigationCauses, lang string) string {
	w, ok := causeWordsByLanguage[lang]
	if !ok {
		w = causeWordsByLanguage[prompts.DefaultWritingLanguage]
	}
	sentence := func(x model.InvestigationCause, clear, unclear string) string {
		statement := trimSentence(x.Statement)
		switch {
		case x.Clear:
			return clear + statement
		case statement == "":
			return unclear
		}
		return unclear + fmt.Sprintf(w.likely, statement)
	}
	parts := []string{sentence(c.Direct, w.direct, w.directUnclear), sentence(c.Root, w.root, w.rootUnclear)}
	if gap := trimSentence(c.Gap); gap != "" {
		parts = append(parts, w.gap+gap)
	}
	return strings.TrimSpace(strings.Join(parts, w.stop) + w.stop)
}

// trimSentence 去掉首尾空白与句末的句号（拼接时统一加）
func trimSentence(s string) string { return strings.TrimRight(strings.TrimSpace(s), "。.") }

// causeForModel 带进提示词的原因，写明把握说的是哪一样；以前只有一句的照旧是那一句与一个把握
func causeForModel(f model.InvestigationFindings) string {
	pct := func(v float64) int { return int(math.Round(v * 100)) }
	if f.Causes == nil {
		return fmt.Sprintf("%s（把握 %d%%）", f.RootCause.Statement, pct(f.Confidence))
	}
	return fmt.Sprintf("%s（把握：直接原因 %d%%，根本原因 %d%%）", trimSentence(f.RootCause.Statement), pct(f.Causes.Direct.Confidence), pct(f.Causes.Root.Confidence))
}

// causeLineForModel 单独成一行时的写法：分两栏的那段话里已经写着直接原因与根本原因，以前只有一句的前面写「根因：」
func causeLineForModel(f model.InvestigationFindings) string {
	if f.Causes == nil {
		return "根因：" + causeForModel(f)
	}
	return causeForModel(f)
}
