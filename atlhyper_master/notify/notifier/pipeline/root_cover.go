// atlhyper_master_v2/notifier/pipeline/root_cover.go
// 源头覆盖：归到源头下面的告警由源头那一条代为通知。
//
//   - 压住：源头的告警在持续时，组员不单独发；组员的反复（只到警告）只要还归在一个进行中的源头下面就不单独发，
//     源头还没升级时也一样（源头升级后它在源头那条的影响范围里）
//   - 不压：源头说过很久之后才变坏的组员（见 told_by_other.go），它自己也发，写上源头；几个一起晚坏的，由其中最上游的那个说
//   - 不压：源头自己没说过、也说不出去（不到最低严重度、被静默、没有接收人），或说给了别的接收人
//   - 放出：不再归在持续中的源头下面时，先核对一次 —— 源头发过通知（它自己的，或它所在那一组的；它已在影响范围里），或组员自己已经不在进行
//     （进入恢复观察或关闭），之前的变化都不再单独补发（root-covered）；只有组员自己的新变化（升级成事件、严重度升高、
//     结束后再开一轮）才单独发。源头从没发过通知、组员仍在进行的，照旧按新告警发出
//   - 源头的恢复通知写出归到它下面的受影响主体现在怎样：已一并恢复的、风险已回落在确认中的、仍未恢复的
package pipeline

import (
	"cmp"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// RootCoverPolicy 源头覆盖写成给人读的一句（起草复盘等给模型的材料用，与上面的做法是同一件事）
const RootCoverPolicy = "归在源头事件下面的受影响事件不单独发：列在源头那条的影响范围里，源头恢复时写出它们是否已一并恢复；只有它自己在源头恢复之后的新变化才单独发。源头通知过之后它才变坏、隔了 15 分钟以上或比源头那条说的还重的，照样单独发，写上源头；源头自己发不出去（不到最低严重度、被静默）、或发给了别的接收人的，受影响的照自己的规则发；受影响的先到了该说的时候、源头也快到了（最多等 5 分钟）就等源头一起说；受影响的那一条先说了并写明了源头的，源头不比它重就不再另说"

// coveringRoot 替它说的是哪一条告警：它归到的源头；源头说的时候它还没坏成现在这样（tellsFor）时换成与它前后脚坏的那个上游，
// 都不能替它说时为空。只到警告的反复照旧算在源头里
func (p *AlertPipeline) coveringRoot(state *alertState, link linkUpdate) string {
	covering := p.linkedTeller(state, link)
	if covering != "" && p.brokeOnItsOwn(state, link) {
		return ""
	}
	return covering
}

// brokeOnItsOwn 归在源头下面，但源头早坏了一刻钟以上，检测看出它是后来自己坏的：单独说一次，写明不是源头带的
func (p *AlertPipeline) brokeOnItsOwn(state *alertState, link linkUpdate) bool {
	facts, root := state.alert.SummaryFacts, p.alerts[link.root]
	return facts != nil && facts.Problem != nil && facts.Problem.OwnFault && root != nil && state.alert.StartsAt.Sub(root.alert.StartsAt) >= aiops.RootLongBefore
}

// linkedTeller 归在源头下面的照平常的规矩由谁替它说，见 coveringRoot
func (p *AlertPipeline) linkedTeller(state *alertState, link linkUpdate) string {
	root := p.alerts[link.root]
	if root == nil || state.alert.Kind == alert.KindFlapping && p.reaches(root, state) || p.coveredBy(root, state) {
		return link.root
	}
	if near := p.alerts[link.near]; near != nil && near.alert.Status == alert.StatusFiring && p.coveredBy(near, state) {
		return link.near
	}
	return ""
}

// coveredBy 另一起能不能替它说；那一起归在一组里的，看组的那一条（还没建的下一轮就建）
func (p *AlertPipeline) coveredBy(other, state *alertState) bool {
	teller := p.tellerOf(other)
	return teller == nil || teller != state && p.tellsFor(teller, state) // 源头是由它自己替着说的：它照常说
}

// tellerOf 这一起由哪一条告警说：自己说过、或正要说的是它自己；归在一组里的是组的那一条（还没建为 nil）
func (p *AlertPipeline) tellerOf(state *alertState) *alertState {
	if group := p.coGroupOf(state); group != "" && !p.spokenFor(state) {
		return p.alerts[group]
	}
	if by := p.speakerFor(state.alert.Fingerprint); by != nil && !state.announced() {
		return by // 归在它下面的那一条替它说过
	}
	return state
}

// heldByRoot 这条告警此刻是否被它归到的源头压住。源头的告警在持续且已通知过人时，记下它已由源头覆盖
func (p *AlertPipeline) heldByRoot(state *alertState) bool {
	link, ok := p.inhibitors[state.alert.Fingerprint]
	if !ok || len(p.spokenSources(state)) > 0 { // 替源头说过的那一条接着说：不然好了没人说
		return false
	}
	covering := p.coveringRoot(state, link)
	if covering == "" {
		return false
	}
	if root := p.alerts[covering]; root != nil && root.alert.Status == alert.StatusFiring {
		teller := p.tellerOf(root)
		if teller == root && !root.announced() && !state.announced() && state.queued != nil && p.aboutToTell(state) && state.alert.Severity.Rank() > root.alert.Severity.Rank() {
			return false // 它正要说、比源头重，源头这时才到：和源头写在同一条通知里，不收进源头那条更轻的里
		}
		if teller != nil && teller.announced() {
			state.rootCovered = true
			if teller != root { // 组的恢复通知照样写出它现在怎样：它不再单独发了
				p.rememberImpact(linkUpdate{root: teller.alert.Fingerprint, child: state.alert.Fingerprint, subject: state.alert.Label(alert.LabelSubject)})
			}
		}
		return true
	}
	// 源头还没有在持续的告警（只到警告）：反复算在源头里；组员自己升级成了事件，源头也快到该说的时候就等它，不然照常发
	return state.alert.Kind == alert.KindFlapping || p.waitsForSource(state, link, p.now())
}

// coveredByRoot 不再被源头压住之后，之前的变化是否仍不单独发。
// 刚从源头下面放出来时核对组员自己的当前状态：已经不在进行的不补发
func (p *AlertPipeline) coveredByRoot(state *alertState) bool {
	if state.rootCovered {
		return true
	}
	if state.suppressedBy != SuppressedByRootIncident {
		return false
	}
	if active, known := p.incidentActive(state.alert.Detail(alert.DetailIncidentID)); known && !active {
		state.rootCovered = true
		return true
	}
	return false
}

// incidentActive 事件此刻是否还在进行（警告 / 事件中）；读不到（没配、没有这一起、读库失败）时 known 为假
func (p *AlertPipeline) incidentActive(incidentID string) (active, known bool) {
	row := p.incidentRow(incidentID)
	if row == nil {
		return false, false
	}
	return isActiveIncident(row), true
}

// incidentRow 事件此刻的那一行；读不到（没配、没有这一起、读库失败）时为 nil
func (p *AlertPipeline) incidentRow(incidentID string) *database.AIOpsIncident {
	if p.repos.Incidents == nil || incidentID == "" {
		return nil
	}
	ctx, cancel := p.storeContext()
	defer cancel()
	row, err := p.repos.Incidents.GetByID(ctx, incidentID)
	if err != nil {
		log.Warn("读取事件的当前状态失败", "incident", incidentID, "err", err)
		return nil
	}
	return row
}

func isActiveIncident(row *database.AIOpsIncident) bool {
	return row.State == string(aiops.StateWarning) || row.State == string(aiops.StateIncident)
}

// IncidentClearingReader 进行中（警告 / 事件中）的这起事件风险是否已降到清除门槛以下、正在等保持期进入恢复观察
// （与事件页「已回落，确认中」同一个判断）；是时返回回落的时刻
type IncidentClearingReader interface {
	IncidentClearingSince(clusterID, subjectKey, incidentID string) (time.Time, bool)
}

// incidentClearing 进行中的事件风险是否已回落、在确认中（状态机的回落状态，与事件页「已回落，确认中」同一个判断）；没配时为假
func (p *AlertPipeline) incidentClearing(row *database.AIOpsIncident) bool {
	if p.repos.Clearing == nil {
		return false
	}
	_, ok := p.repos.Clearing.IncidentClearingSince(row.ClusterID, row.Subject, row.ID)
	return ok
}

// noteLinkedRoot 要发出的这一条归在源头下面时，写进是哪个源头：源头要再等几分钟才升级，先从外面看到的（入口打不开）发得早，
// 收到的人不用自己去找是谁引起的。不归在谁下面时去掉上一次写的
func (p *AlertPipeline) noteLinkedRoot(state *alertState) {
	root, only := "", ""
	if b := p.blamedBy(state); b != nil {
		if root = b.EntityKey(); b.OnlyCaller() {
			only = map[bool]string{true: alert.OnlyCallerFails, false: alert.OnlyCallerSlow}[b.Failing]
		}
	}
	if link, ok := p.inhibitors[state.alert.Fingerprint]; ok {
		if row := p.incidentRow(strings.TrimPrefix(cmp.Or(p.coveringRoot(state, link), link.root), alert.IncidentFingerprint(""))); row != nil && isActiveIncident(row) {
			root, only = row.Subject, ""
		}
	}
	if root != state.alert.Detail(alert.DetailLinkedRoot) {
		state.alert.Details = withDetail(state.alert.Details, alert.DetailLinkedRoot, root)
	}
	if only != state.alert.Detail(alert.DetailLinkedOnlyCaller) {
		state.alert.Details = withDetail(state.alert.Details, alert.DetailLinkedOnlyCaller, only)
	}
}

// rememberImpact 记下归到源头下面过的受影响事件（源头恢复时写影响对象用；关联解除后仍记着）
func (p *AlertPipeline) rememberImpact(update linkUpdate) {
	impacts := p.rootImpacts[update.root]
	if impacts == nil {
		impacts = map[string]string{}
		p.rootImpacts[update.root] = impacts
	}
	if update.subject != "" || impacts[update.child] == "" {
		impacts[update.child] = update.subject
	}
}

// noteImpactOutcome 源头的恢复要发出：按受影响事件此刻的状态写进告警详情（发出与重试都按详情渲染）
func (p *AlertPipeline) noteImpactOutcome(state *alertState) {
	impacts := p.rootImpacts[state.alert.Fingerprint]
	if len(impacts) == 0 || p.repos.Incidents == nil {
		return
	}
	var recovered, clearing, ongoing, unknown []string
	for child, subject := range impacts {
		incidentID := strings.TrimPrefix(child, alert.IncidentFingerprint(""))
		if subject == "" {
			subject = incidentID
		}
		switch row := p.incidentRow(incidentID); {
		case row == nil:
			unknown = append(unknown, subject)
		case !isActiveIncident(row):
			recovered = append(recovered, subject)
		case p.incidentClearing(row):
			clearing = append(clearing, subject)
		default:
			ongoing = append(ongoing, subject)
		}
	}
	details := state.alert.Details
	for key, subjects := range map[string][]string{
		alert.DetailImpactRecovered: recovered, alert.DetailImpactClearing: clearing, alert.DetailImpactOngoing: ongoing, alert.DetailImpactUnknown: unknown,
	} {
		sort.Strings(subjects)
		details = withDetail(details, key, strings.Join(subjects, ","))
	}
	state.alert.Details = details
	left := ongoing
	for _, subject := range clearing { // 错误日志按最近几分钟的条数算，总要晚一会儿才降完：已经降下来、在确认的不算没好
		if !aiops.IsClusterLogs(subject) {
			left = append(left, subject)
		}
	}
	recovered = notParties(&state.alert, recovered)
	noteTogether(&state.alert, recovered, left)
}

// pruneRootImpacts 源头的告警不在了、也没有关联指向它：它的影响记录没用了
func (p *AlertPipeline) pruneRootImpacts() {
	if len(p.rootImpacts) == 0 {
		return
	}
	linked := map[string]bool{}
	for _, link := range p.inhibitors {
		linked[link.root] = true
	}
	for root := range p.rootImpacts {
		if p.alerts[root] == nil && !linked[root] {
			delete(p.rootImpacts, root)
		}
	}
}
