// late_source.go 源头与被它带坏的，谁先到都只说一条：
//   - 被带坏的先到了该告诉人的时候，源头已经开了、还差几分钟：等它一起说。最多等 sourceWait，
//     从外面打不开这类「严重」的不等，比源头重的也不等
//   - 被带坏的先说了、也写明了是谁：源头随后不另说一遍，除非它比说过的更重；归在它下面的别的几条也由那一条替它们说。
//     说过的那一条好了，等源头一起说好了；等满还没好的，写上还没好的是它
package pipeline

import (
	"encoding/json"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

// sourceWait 一条最多为等源头晚说这么久
const sourceWait = 5 * time.Minute

// sourceDueIn 一起事件开立之后最多这么久就到该告诉人的时候：状态机开了之后再看五分钟，头尾各差一两份快照，加上走到这里的几秒
const sourceDueIn = 6*time.Minute + 30*time.Second

// SuppressedByAffected 抑制原因：归在它下面的那一条已经说过、写明了是它，它自己不另说
const SuppressedByAffected = "told-by-affected"

// waitsForSource 归到的源头已经开了、还没告诉人，就快到时候了：先不单独说
func (p *AlertPipeline) waitsForSource(state *alertState, link linkUpdate, now time.Time) bool {
	if state.announced() || state.alert.Severity.Rank() >= alert.SeverityCritical.Rank() || state.alert.Kind == alert.KindFlapping {
		return false
	}
	if !state.waitsSince.IsZero() && now.Sub(state.waitsSince) >= sourceWait {
		return false
	}
	row := p.incidentRow(strings.TrimPrefix(link.root, alert.IncidentFingerprint("")))
	if row == nil || !isActiveIncident(row) || p.incidentClearing(row) || row.IsExpected() || now.Sub(row.CreatedAt) >= sourceDueIn {
		return false
	}
	if state.alert.Severity.Rank() > alert.Severity(row.Severity).Rank() { // 源头比它轻：说的时候看不出它这么重，多半也不是一回事
		return false
	}
	state.waitsSince = firstSet(state.waitsSince, now)
	return true
}

// toldByAffected 归在它下面的那一条已经告诉过人、写明了是它，不比那时说的更重
func (p *AlertPipeline) toldByAffected(state *alertState) bool {
	own := state.alert.Fingerprint
	if state.announced() || state.alert.Status != alert.StatusFiring || p.coGroupOf(state) != "" { // 归在一组里的由组的那一条说
		delete(p.spokenBy, own)
		return false
	}
	if by := p.speakerFor(own); by != nil && state.alert.Severity.Rank() <= by.lastNotifiedSeverity.Rank() {
		return true
	}
	delete(p.spokenBy, own)
	for _, child := range sortedKeys(p.inhibitors) {
		by := p.alerts[child]
		if p.inhibitors[child].root != own || by == nil || by.alert.Status != alert.StatusFiring || !by.announced() || !p.names(by, state) ||
			state.alert.Severity.Rank() > by.lastNotifiedSeverity.Rank() || state.worsened().Sub(by.changeToldAt) >= aiops.RootLongBefore || !p.reaches(by, state) {
			continue
		}
		p.spokenBy[own] = child
		return true
	}
	return false
}

// speakerFor 替这个源头说过的那一条；没有、或那一条已经不在了为 nil
func (p *AlertPipeline) speakerFor(source string) *alertState {
	if by, ok := p.spokenBy[source]; ok {
		return p.alerts[by]
	}
	return nil
}

// spokenSources 这一条替哪几个源头说过
func (p *AlertPipeline) spokenSources(state *alertState) (sources []*alertState) {
	for _, source := range sortedKeys(p.spokenBy) {
		if other := p.alerts[source]; other != nil && other != state && p.spokenBy[source] == state.alert.Fingerprint {
			sources = append(sources, other)
		}
	}
	return sources
}

// markTold 别的那一条已经把它写出来了：算告诉过人，不再另说；它好的时候照常说
func (p *AlertPipeline) markTold(state *alertState, severity alert.Severity, now time.Time) {
	state.wantKind, state.force, state.suppressedBy = "", false, ""
	state.lastNotifiedKind, state.lastNotifiedSeverity, state.toldFacts = alert.KindFiring, severity, state.alert.SummaryFacts
	state.lastNotifiedAt, state.firstToldAt, state.changeToldAt = now, now, now
	p.persist(state)
}

// blamedBy 这一起多出来的时间或失败都花在哪一个数据库、外部地址上（实体键）：说的时候写明源头是它；看不出为空串
func (p *AlertPipeline) blamedBy(state *alertState) string {
	row := p.incidentRow(state.alert.Detail(alert.DetailIncidentID))
	if row == nil || row.BlamedJSON == "" || state.alert.Details[alert.DetailCoGroupCheck] != "" {
		return ""
	}
	b := aiops.DependencyBlame{}
	if json.Unmarshal([]byte(row.BlamedJSON), &b) != nil || b.Name == "" {
		return ""
	}
	return b.EntityKey()
}

// names 那一条说的时候写明了源头是它：写了「源头：」，或「背后的……一个就绪的都没有」
func (p *AlertPipeline) names(by, source *alertState) bool {
	subject := source.alert.Label(alert.LabelSubject)
	if subject == "" {
		return false
	}
	if by.alert.Detail(alert.DetailLinkedRoot) == subject {
		return true
	}
	facts := by.alert.SummaryFacts
	return facts != nil && facts.Behind != nil && facts.Behind.Subject == subject
}
