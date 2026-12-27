// atlhyper_master_v2/notifier/pipeline/state.go
// 管道的内存状态：告警、分组、批次，以及一轮处理用到的配置快照
package pipeline

import (
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
	"AtlHyper/atlhyper_master_v2/notifier/routing"
)

// alertState 一条告警及其通知状态
type alertState struct {
	alert alert.Alert

	// 落库的通知状态
	lastNotifiedAt       time.Time      // 最近一次进入发送（含「没有接收人」）的时刻
	lastNotifiedKind     alert.Kind     // 本次持续期间最近一次已通知的变化；空 = 这次持续还没通知过任何人
	lastNotifiedSeverity alert.Severity // 那次通知时的严重度
	notifyCount          int
	suppressedBy         string
	silencedBy           int64
	// rootCovered 归在源头下面时已由源头的通知覆盖（或在那时已经结束）：不再被源头压住后，之前的变化也不单独补发。
	// 落库为 suppressedBy = root-covered；自己的新变化清掉它
	rootCovered bool
	// 反复的合并（见 reoccur.go）：这一轮反复的次数、最近一次发「反复出现」的时刻、恢复通知压到何时、这次结束后不再有通知的时刻
	reoccurrences     int
	reoccurNotifiedAt time.Time
	resolveHeldUntil  time.Time
	settledAt         time.Time
	// worsenedAt 它自己坏到现在这样的时刻；firstToldAt、changeToldAt 这次持续第一次、最近一次（重复提醒不算）
	// 通知人的时刻（见 told_by_other.go）
	worsenedAt, firstToldAt, changeToldAt time.Time

	// 只在内存里
	toldFacts     *alert.SummaryFacts // 最近一次把变化告诉人时说的内容；重启后不知道
	lastAttemptAt time.Time           // 最近一次为它做通知决定的时刻；重复提醒从这里起算
	waitsSince    time.Time           // 从什么时候起在等源头一起说（见 late_source.go）；没在等为零
	settlesAt     time.Time           // 重启后恢复的：这一刻之前不发重复提醒，先等引擎看过还在不在（见 long_gap.go）
	wantKind      alert.Kind          // 等待路由的变化；空 = 没有
	force         bool                // 这次路由跳过去重（静默 / 抑制解除后按新告警发出）
	queued        *groupKey           // 它在哪个分组里有待发的内容；nil = 没有
}

// held 是否被静默或抑制压住
func (s *alertState) held() bool { return s.silencedBy != 0 || s.suppressedBy != "" }

// announced 这次持续是否已经通知过人
func (s *alertState) announced() bool { return s.lastNotifiedKind != "" }

// unheard 这次持续已经轮到它说过，只是没有接收人
func (s *alertState) unheard() bool {
	return !s.announced() && s.lastNotifiedAt.After(s.alert.StartsAt)
}

// row 转成库里的一行
func (s *alertState) row() *database.NotifyAlert {
	row := &database.NotifyAlert{
		Fingerprint: s.alert.Fingerprint, Source: string(s.alert.Source), ClusterID: s.alert.ClusterID,
		Severity: string(s.alert.Severity), Status: string(s.alert.Status), Kind: string(s.alert.Kind),
		Title: s.alert.Title, Summary: s.alert.Summary, SummaryFacts: s.alert.SummaryFacts.JSON(), Labels: s.alert.Labels, Details: s.alert.Details,
		StartsAt: s.alert.StartsAt, EndsAt: s.alert.EndsAt, UpdatedAt: s.alert.UpdatedAt,
		LastNotifiedKind: string(s.lastNotifiedKind), LastNotifiedSeverity: string(s.lastNotifiedSeverity),
		NotifyCount: s.notifyCount, SuppressedBy: s.suppressedBy, SilencedBy: s.silencedBy,
		Reoccurrences: s.reoccurrences, ReoccurNotifiedAt: optionalTime(s.reoccurNotifiedAt),
		ResolveHeldUntil: optionalTime(s.resolveHeldUntil), SettledAt: optionalTime(s.settledAt),
		WorsenedAt: optionalTime(s.worsenedAt), FirstToldAt: optionalTime(s.firstToldAt), ChangeToldAt: optionalTime(s.changeToldAt),
	}
	if !s.lastNotifiedAt.IsZero() {
		notifiedAt := s.lastNotifiedAt
		row.LastNotifiedAt = &notifiedAt
	}
	return row
}

// alertFromRow 库里的一行 → 告警对象
func alertFromRow(row *database.NotifyAlert) alert.Alert {
	return alert.Alert{
		Fingerprint: row.Fingerprint, Source: alert.Source(row.Source), ClusterID: row.ClusterID,
		Severity: alert.Severity(row.Severity), Status: alert.Status(row.Status), Kind: alert.Kind(row.Kind),
		Title: row.Title, Summary: row.Summary, SummaryFacts: alert.ParseSummaryFacts(row.SummaryFacts), Labels: row.Labels, Details: row.Details,
		StartsAt: row.StartsAt, EndsAt: row.EndsAt, UpdatedAt: row.UpdatedAt,
	}
}

// stateFromRow 库里的一行 → 内存状态
func stateFromRow(row *database.NotifyAlert) *alertState {
	state := &alertState{
		alert:                alertFromRow(row),
		lastNotifiedKind:     alert.Kind(row.LastNotifiedKind),
		lastNotifiedSeverity: alert.Severity(row.LastNotifiedSeverity),
		notifyCount:          row.NotifyCount,
		suppressedBy:         row.SuppressedBy,
		silencedBy:           row.SilencedBy,
		// 重启前被源头压住的：关联要等引擎重新发来，这之前不当成刚放出来的补发
		rootCovered: row.SuppressedBy == SuppressedByRootCovered || row.SuppressedBy == SuppressedByRootIncident,
	}
	if row.LastNotifiedAt != nil {
		state.lastNotifiedAt = *row.LastNotifiedAt
	}
	state.reoccurrences = row.Reoccurrences
	state.reoccurNotifiedAt = timeOrZero(row.ReoccurNotifiedAt)
	state.resolveHeldUntil = timeOrZero(row.ResolveHeldUntil)
	state.settledAt = timeOrZero(row.SettledAt)
	state.worsenedAt, state.firstToldAt, state.changeToldAt = timeOrZero(row.WorsenedAt), timeOrZero(row.FirstToldAt), timeOrZero(row.ChangeToldAt)
	return state
}

func optionalTime(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

func timeOrZero(at *time.Time) time.Time {
	if at == nil {
		return time.Time{}
	}
	return *at
}

// groupKey 分组的键：同一条规则（0 = 默认策略）+ 同一个集群
type groupKey struct {
	ruleID    int64
	clusterID string
}

// groupState 一个分组
type groupState struct {
	pending        map[string]alert.Kind // 指纹 → 待发的变化
	order          []string              // 待发内容的入组顺序
	firstPendingAt time.Time             // 这一批待发内容里最早的入组时刻
	lastFlushAt    time.Time             // 上一次发出的时刻；零值 = 还没发过
	timing         routing.Timing
}

// flushAt 这一批待发内容什么时候发：入组后等满「分组等待」；这组刚发过的话，还要距上次发出满「分组间隔」
func (g *groupState) flushAt() time.Time {
	at := g.firstPendingAt.Add(g.timing.GroupWait)
	if !g.lastFlushAt.IsZero() {
		if next := g.lastFlushAt.Add(g.timing.GroupInterval); next.After(at) {
			at = next
		}
	}
	return at
}

// batchItem 批次里的一条告警及这次要说的变化；或一条说明（noticeID 非空，批次里只有它一项）
type batchItem struct {
	fingerprint string
	kind        alert.Kind
	noticeID    string
	severity    alert.Severity // 进批次时告警的严重度；重启后恢复的取告警上次通知时的，告警已结束的没有（空）
}

// batchState 一个批次：一条消息发给一个接收人
type batchState struct {
	id            string
	seq           int
	receiverID    int64
	items         []batchItem
	attempts      int
	nextAttemptAt time.Time
	restored      bool // 重启后从库里恢复的：发之前按现在的配置重看（见 recheck.go）
	overdue       bool // 停了很久才起来、等引擎看过才发的（见 long_gap.go）
}

// settings 一轮处理用到的配置快照
type settings struct {
	policy    *database.NotifyPolicy
	rules     []*database.NotifyRule
	receivers []*database.NotifyReceiver
	silences  []*database.NotifySilence
	windows   []*database.MaintenanceWindow
}

// receiver 按 id 找接收人；已不存在时返回 nil
func (s *settings) receiver(id int64) *database.NotifyReceiver {
	for _, receiver := range s.receivers {
		if receiver.ID == id {
			return receiver
		}
	}
	return nil
}

// route 当前配置下这条告警的路由结果
func (s *settings) route(a *alert.Alert) routing.Decision {
	return routing.Route(s.policy, s.rules, s.receivers, routing.TargetOf(a))
}

// sourceEnabled 这个来源的告警此刻是否允许通知。事件与旧的 K8s 事件告警各有开关；心跳与监控数据断了没有开关
func (s *settings) sourceEnabled(source alert.Source) bool {
	switch source {
	case alert.SourceIncident:
		return s.policy.IncidentAlertsEnabled
	case alert.SourceK8sEvent:
		return s.policy.K8sEventAlertsEnabled
	default:
		return true
	}
}

// loadSettings 读出当前的策略、规则、接收人、静默与维护时段
func (p *AlertPipeline) loadSettings() (*settings, error) {
	ctx, cancel := p.storeContext()
	defer cancel()

	policy, err := p.repos.Policy.Get(ctx)
	if err != nil {
		return nil, err
	}
	rules, err := p.repos.Rules.List(ctx)
	if err != nil {
		return nil, err
	}
	receivers, err := p.repos.Receivers.List(ctx)
	if err != nil {
		return nil, err
	}
	silences, err := p.repos.Silences.List(ctx)
	if err != nil {
		return nil, err
	}
	p.current = &settings{policy: policy, rules: rules, receivers: receivers, silences: silences, windows: p.loadWindows(ctx)}
	return p.current, nil
}

// sortedFingerprints 全部告警的指纹，按字典序 —— map 的遍历顺序不固定，处理顺序要稳定
func (p *AlertPipeline) sortedFingerprints() []string {
	fingerprints := make([]string, 0, len(p.alerts))
	for fingerprint := range p.alerts {
		fingerprints = append(fingerprints, fingerprint)
	}
	sort.Strings(fingerprints)
	return fingerprints
}

// sortedGroupKeys 全部分组的键，先按集群、再按规则
func (p *AlertPipeline) sortedGroupKeys() []groupKey { return sortedGroups(p.groups) }

// sortedGroups 分组的键，先按集群、再按规则
func sortedGroups[G any](groups map[groupKey]G) []groupKey {
	keys := make([]groupKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].clusterID != keys[j].clusterID {
			return keys[i].clusterID < keys[j].clusterID
		}
		return keys[i].ruleID < keys[j].ruleID
	})
	return keys
}

// persist 把告警状态写回库。失败只记日志：内存里的状态仍然有效，下次变化时会再写
func (p *AlertPipeline) persist(state *alertState) {
	ctx, cancel := p.storeContext()
	defer cancel()
	if err := p.repos.Alerts.Upsert(ctx, state.row()); err != nil {
		log.Error("告警落库失败", "fingerprint", state.alert.Fingerprint, "err", err)
	}
}
