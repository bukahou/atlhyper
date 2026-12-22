// atlhyper_master_v2/aiops/enricher/links_context.go
// 调查与复盘上下文里的「归并关系」一节：拓扑归并把受影响事件挂到源头下（aiops/grouping），关联与事件详情的 root / impacted 同一份。
// 源头写受影响的各起，受影响的一起写源头与源头的调查结论；写明这是按依赖与先后的判定
package enricher

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/grouping"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/truncate"
	"AtlHyper/model_v3/testtools"
)

// MaxLinkedEntries 「归并关系」一节最多列几起受影响的事件（其余写共几起）
const MaxLinkedEntries = 20

// maxLinkedDetailRunes 受影响事件主证据原文的长度上限
const maxLinkedDetailRunes = 160

// LinkReader 一起事件的归并关系（aiops.Engine 满足）
type LinkReader interface {
	// IncidentLinks 与事件详情的 root / impacted 同一份（曾经有过的关联，解除了也算）
	IncidentLinks(ctx context.Context, clusterID, incidentID string) (root *aiops.IncidentLinkRef, impacted []aiops.IncidentLinkRef)
	// LinkedRoot 这一起现在归在哪个源头下；没有为空串
	LinkedRoot(incidentID string) string
	// IncidentImpacts 被这一起连带、自己没开事件的对象（与事件详情的 impacts 同一份）
	IncidentImpacts(ctx context.Context, incidentID string) []aiops.IncidentAffected
}

// SetLinks 接上归并关系：调查与复盘的上下文写明这起事件归到哪个源头下、或哪些事件归到它下面；
// 现在归在源头下的一起不另外自动调查（不接时都没有）
func (e *Enricher) SetLinks(r LinkReader) { e.links = r }

// linkedRoot 这一起现在归在哪个源头下（不接归并关系时为空串）
func (e *Enricher) linkedRoot(incidentID string) string {
	if e.links == nil {
		return ""
	}
	return e.links.LinkedRoot(incidentID)
}

// skipLinked 归到源头下的这一起不自动调查：时间线记一条（调查与复盘见源头）
func (e *Enricher) skipLinked(ctx context.Context, incidentID, rootID string) {
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	log.Info("这一起归到源头下，调查与复盘见源头，不另外自动调查", "incident", incidentID, "root", rootID)
	e.recordSkip(ctx, incidentID, time.Now(), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipLinked, RootIncidentID: rootID})
}

// linkedIncident 归并关系里的另一起：它的记录、从受影响的一起走到源头的路径、主证据那一句（给模型的写法；没有证据为空）
type linkedIncident struct {
	row      *database.AIOpsIncident
	path     []aiops.LinkPathStep
	headline string
}

// rootFinding 源头最近一次调查的根因那一句，与按几点的情况查的、那之后源头变了没有（asOfNote）；unread 没读到
type rootFinding struct {
	statement  string
	confidence float64
	asOf       string
	unread     bool
}

// incidentLinks 这起事件的归并关系：归到的源头（受影响的一起才有）与源头的调查结论，归到它下面的受影响事件（源头才有）
type incidentLinks struct {
	root *linkedIncident
	// rootUnread 归到了源头下、但源头的记录没读到：源头的事件号
	rootUnread string
	finding    *rootFinding
	impacted   []linkedIncident
	total      int // 归到它下面的一共几起（impacted 可能截断）
	// affected 被这一起连带、自己没开事件的对象（见 impacts_context.go）
	affected []aiops.IncidentAffected
}

// empty 没有任何归并关系，也没有被连带的对象
func (l *incidentLinks) empty() bool {
	return l == nil || (l.root == nil && l.rootUnread == "" && l.total == 0 && len(l.affected) == 0)
}

// readLinks 读这起事件的归并关系；没接上、没有关联时为 nil。另一端的事件读不到的跳过
func (e *Enricher) readLinks(ctx context.Context, inc *database.AIOpsIncident) *incidentLinks {
	if e.links == nil {
		return nil
	}
	root, impacted := e.links.IncidentLinks(ctx, inc.ClusterID, inc.ID)
	affected := e.links.IncidentImpacts(ctx, inc.ID)
	if root == nil && len(impacted) == 0 && len(affected) == 0 {
		return nil
	}
	out := &incidentLinks{total: len(impacted), affected: affected}
	if root != nil {
		out.root = e.linkedOf(ctx, *root)
		if out.root != nil {
			out.finding = e.rootFindingOf(ctx, out.root.row)
		} else {
			out.rootUnread = root.IncidentID
		}
	}
	for _, ref := range impacted[:min(len(impacted), MaxLinkedEntries)] {
		if li := e.linkedOf(ctx, ref); li != nil {
			out.impacted = append(out.impacted, *li)
		}
	}
	return out
}

// linkedOf 关联另一端的那一起：库里的记录与主证据（与事件页的主证据同一个判断）；读不到为 nil
func (e *Enricher) linkedOf(ctx context.Context, ref aiops.IncidentLinkRef) *linkedIncident {
	row, err := e.incidentRepo.GetByID(ctx, ref.IncidentID)
	if err != nil || row == nil {
		log.Warn("读归并关系里的事件失败，上下文里不列这一起", "incident", ref.IncidentID, "err", err)
		return nil
	}
	li := &linkedIncident{row: row, path: ref.Path}
	if signals, err := e.incidentRepo.GetSignals(ctx, ref.IncidentID); err == nil {
		li.headline = headlineForModel(incident.BuildEvidence(signals))
	}
	return li
}

// headlineForModel 主证据那一句（与事件页的主证据同一个判断 incident.BuildHeadline）：问题的叫法 + 原因（给模型的写法）+ 最近一次的原文
func headlineForModel(evidence []aiops.IncidentEvidence) string {
	h := incident.BuildHeadline(evidence, 0)
	if h == nil {
		return ""
	}
	text := aiops.ProblemLabel(h.Signal, "")
	if reason := aiops.ReasonForModel(h.Signal, h.Reason); reason != "" {
		text += "（" + reason + "）"
	}
	for _, ev := range evidence {
		if ev.Signal == h.Signal && ev.Reason == h.Reason {
			if detail := strings.TrimSpace(ev.ForModel().Detail); detail != "" {
				text += "：" + truncate.Runes(detail, maxLinkedDetailRunes, "…")
			}
			break
		}
	}
	return text
}

// rootFindingOf 源头最近一次带结构化结论的调查；还没有为 nil
func (e *Enricher) rootFindingOf(ctx context.Context, root *database.AIOpsIncident) *rootFinding {
	if e.reportRepo == nil {
		return nil
	}
	reports, err := e.reportRepo.ListByIncident(ctx, root.ID)
	if err != nil {
		log.Warn("读源头的调查失败，上下文写明没读到", "root", root.ID, "err", err)
		return &rootFinding{unread: true}
	}
	r := database.LatestReport(reports, ai.RoleAnalysis, structured)
	if r == nil {
		return nil
	}
	timeline, err := e.incidentRepo.GetTimeline(ctx, root.ID)
	if err != nil {
		log.Warn("读源头的时间线失败，上下文写明没读到", "root", root.ID, "err", err)
		return &rootFinding{unread: true}
	}
	var f model.InvestigationFindings
	if err := json.Unmarshal([]byte(r.Findings), &f); err != nil || f.RootCause.Statement == "" {
		return nil
	}
	return &rootFinding{statement: f.RootCause.Statement, confidence: f.Confidence, asOf: asOfNote(r, root, timeline, e.location)}
}

// structured 交了结构化结论的报告（旧的文字报告没有）
func structured(r *database.AIReport) bool { return r.Findings != "" }

// hide 去掉主体在测试工具名单命名空间里的另一端（与同时段、同组的事件同一条规则）
func (l *incidentLinks) hide(list testtools.List) {
	if l == nil || list.IsEmpty() {
		return
	}
	hidden := func(row *database.AIOpsIncident) bool { return list.HasNamespace(namespaceOf(row.Subject)) }
	if l.root != nil && hidden(l.root.row) {
		l.root, l.finding = nil, nil
	}
	kept := l.impacted[:0]
	for _, li := range l.impacted {
		if hidden(li.row) {
			l.total--
			continue
		}
		kept = append(kept, li)
	}
	l.impacted = kept
	l.affected = visibleAffected(l.affected, list)
}

// linkedIDs 归并关系里列出的事件号（「同时段其他事件」里不再重复列它们）
func (l *incidentLinks) linkedIDs() map[string]bool {
	ids := map[string]bool{}
	if l == nil {
		return ids
	}
	if l.root != nil {
		ids[l.root.row.ID] = true
	}
	for _, li := range l.impacted {
		ids[li.row.ID] = true
	}
	return ids
}

// linkBasisText 判定口径（源头与受影响的一起都写）
var linkBasisText = fmt.Sprintf("判定口径：依赖图上沿调用 / 选中 / 运行在 / 转发到走得到、且源头开始不晚于它 %d 分钟，AtlHyper 判定为受源头影响；"+
	"这是按依赖与先后的判定，不是逐条请求的证明。", int(grouping.StartSkew/time.Minute))

// describeLinks 「归并关系」一节；没有关联为空串。loc 是显示时区。⛔ 不写工具名（这一节也进后台摘要）
func describeLinks(l *incidentLinks, loc *time.Location) string {
	if l.empty() {
		return ""
	}
	var b strings.Builder
	if l.root != nil {
		r := l.root.row
		fmt.Fprintf(&b, "这起事件归到源头 %s 下（受它影响）：源头的对象 %s，%s 开始，峰值严重度 %s，%s，现在%s。\n",
			r.ID, aiops.DescribeEntity(r.Subject), stamp(r.StartedAt.In(locOr(loc, r.StartedAt))), aiops.SeverityLabel(r.Severity),
			escalatedText(r), aiops.IncidentStateLabel(r.State))
		if path := pathText(l.root.path); path != "" {
			fmt.Fprintf(&b, "依赖路径（从这一起走到源头）：%s\n", path)
		}
		if l.root.headline != "" {
			fmt.Fprintf(&b, "源头的主证据：%s\n", l.root.headline)
		}
		b.WriteString("归到源头下的事件不另外自动调查、不自动起草复盘，以源头为准；查这一起时先看源头的问题是不是也解释了它，解释不了的再查它自己的原因。\n")
		switch f := l.finding; {
		case f == nil:
			b.WriteString("源头还没有调查结论。\n")
		case f.unread:
			b.WriteString("源头的调查结论没读到（读库失败），不能据此说源头还没查过。\n")
		default:
			fmt.Fprintf(&b, "源头的调查结论（%s）：%s（把握 %.0f%%）\n", f.asOf, f.statement, f.confidence*100)
		}
	}
	if l.rootUnread != "" {
		fmt.Fprintf(&b, "这起事件归到源头 %s 下（受它影响），但源头的记录没读到（读库失败）。\n", l.rootUnread)
	}
	if l.total > 0 {
		fmt.Fprintf(&b, "这起事件是源头：下面 %d 起事件按依赖路径归到它下面（受它影响）：\n", l.total)
		for _, li := range l.impacted {
			r := li.row
			fmt.Fprintf(&b, "- %s：对象 %s，%s 开始，峰值严重度 %s，%s，现在%s", r.ID, aiops.DescribeEntity(r.Subject),
				stamp(r.StartedAt.In(locOr(loc, r.StartedAt))), aiops.SeverityLabel(r.Severity), escalatedText(r), aiops.IncidentStateLabel(r.State))
			if path := pathText(li.path); path != "" {
				fmt.Fprintf(&b, "；依赖路径：%s", path)
			}
			if li.headline != "" {
				fmt.Fprintf(&b, "；主证据：%s", li.headline)
			}
			b.WriteString("\n")
		}
		if omitted := l.total - len(l.impacted); omitted > 0 {
			fmt.Fprintf(&b, "… 另有 %d 起因长度限制或读不到没有列出\n", omitted)
		}
		b.WriteString("这些受影响的事件不另外自动调查、不自动起草复盘：这一起的调查与复盘要把它们算进来（影响、范围）。\n")
	}
	writeAffected(&b, l.affected, loc)
	b.WriteString(linkBasisText)
	return b.String()
}

// escalatedText 升级过没有
func escalatedText(r *database.AIOpsIncident) string {
	if r.EscalatedAt != nil {
		return "升级到过事件中"
	}
	return "没有升级到事件中"
}

// pathText 依赖路径写成「对象 → 边 → 对象」（边按说法写）；没有路径为空串
func pathText(path []aiops.LinkPathStep) string {
	if len(path) == 0 {
		return ""
	}
	var b strings.Builder
	for i, step := range path {
		if i > 0 {
			b.WriteString(" → " + aiops.EdgeLabel(step.Edge) + " → ")
		}
		b.WriteString(aiops.DescribeEntity(step.EntityKey))
	}
	return b.String()
}

// locOr 显示时区；没设时用时刻自己的
func locOr(loc *time.Location, t time.Time) *time.Location {
	if loc == nil {
		return t.Location()
	}
	return loc
}

// withoutLinked 去掉已在归并关系里列出的事件
func withoutLinked(list []*database.AIOpsIncident, linked map[string]bool) []*database.AIOpsIncident {
	if len(linked) == 0 {
		return list
	}
	out := make([]*database.AIOpsIncident, 0, len(list))
	for _, inc := range list {
		if !linked[inc.ID] {
			out = append(out, inc)
		}
	}
	return out
}
