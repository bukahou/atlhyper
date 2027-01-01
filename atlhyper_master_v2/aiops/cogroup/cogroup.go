// Package cogroup 同一时刻一起出问题的事件归成一组：同一个集群、同一条检测（同一项自带检测，或同一条告警条件）、
// 开立时间彼此相隔不超过 model.CoGroupWindowSeconds 的事件达到 model.CoGroupMinIncidents 起，归成「同时发生的一组」。
// 风险状态机开的事件另按节点（NodeRule）、同一次发布（ReleaseRule）、同一组副本（ReplicaRule）归，各有自己的窗口与起数。
// 组成之后，从代表开立起窗口内再开立的同类事件加入这一组。代表 = 最早开立的，同一时刻按主体键、再按事件号排（结果可重复）。
//
// 这只是「同时发生」，不是因果上的源头（拓扑归并的 Root 才是）：一组只调查一次、只起草一次复盘、通知合成一条，
// 各事件自己的生命周期不变。归组只看开立的那一刻。
//
// Tracker 只在内存里记着窗口内开立的同类事件与没关闭的事件属于哪一组；组的关系落库，重启时由调用方放回（Restore）
package cogroup

import (
	"sort"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/store/database"
)

const (
	// settle 只有它自己时自动调查先等多久：同一轮判断里一起开立的事件是一条一条发出来的，等它们都到了再定
	settle = 5 * time.Second
	// replicaPrefix 副本组的规则前缀（ReplicaRule）
	replicaPrefix = "replica:"
	// nodePrefix 节点组的规则前缀（NodeRule）
	nodePrefix = "node:"
	// releasePrefix 同一次发布的规则前缀（ReleaseRule）
	releasePrefix = "release:"
	// releaseSep 发布规则里来源、应用、提交号之间的分隔（应用名与提交号里不会有）
	releaseSep = "|"
)

// limits 一种规则的窗口与起数
type limits struct {
	window     time.Duration
	min        int
	waitWindow bool // 代表的自动调查等到窗口结束（同一时刻一起开立的那种）；副本组只等 settle，后来的组员加入后另行重查
	// anchored 代表固定是节点那一起（Opened.Anchor），不按开立先后；组员在它开立前后 window 之内都算；
	// 组员与它自己的自动调查都等 wait（组员等它来，它等组员陆续开立）
	anchored bool
	wait     time.Duration
}

var (
	simultaneousLimits = limits{window: time.Duration(model.CoGroupWindowSeconds) * time.Second, min: model.CoGroupMinIncidents, waitWindow: true}
	replicaLimits      = limits{window: time.Duration(model.ReplicaGroupWindowSeconds) * time.Second, min: model.ReplicaGroupMinIncidents}
	nodeLimits         = limits{window: time.Duration(model.NodeGroupWindowSeconds) * time.Second, min: 2, anchored: true,
		wait: time.Duration(model.NodeGroupWaitSeconds) * time.Second}
	// 同一次发布与副本组一样只等 settle：后来的组员加入后代表另行重查（每组最多一次），不为等组员推迟第一次调查
	releaseLimits = limits{window: time.Duration(model.ReleaseGroupWindowSeconds) * time.Second, min: model.ReleaseGroupMinIncidents}
)

func limitsOf(rule string) limits {
	switch {
	case IsReplicaRule(rule):
		return replicaLimits
	case IsNodeRule(rule):
		return nodeLimits
	case IsReleaseRule(rule):
		return releaseLimits
	}
	return simultaneousLimits
}

// ReleaseRule 风险状态机开的事件按「同一次发布带出」归组的规则：来源、同步的应用、提交号；任一项为空时为空串（不归组）
func ReleaseRule(r aiops.SyncedRelease) string {
	if r.Origin == "" || r.App == "" || r.Revision == "" {
		return ""
	}
	return releasePrefix + r.Origin + releaseSep + r.App + releaseSep + r.Revision
}

// ReleaseMemberHeavier 同一次发布的组里，组员的严重度是不是比代表的峰值更高：这种组员单独自动调查，
// 复盘也不算在代表那一起
func ReleaseMemberHeavier(memberSeverity, representativeSeverity string) bool {
	return severity.Rank(memberSeverity) > severity.Rank(representativeSeverity)
}

// IsReleaseRule 是不是同一次发布的规则
func IsReleaseRule(rule string) bool { return strings.HasPrefix(rule, releasePrefix) }

// ReleaseOf 同一次发布的规则是哪一次发布；不是发布的规则、或写法认不出时为 nil
func ReleaseOf(rule string) *aiops.SyncedRelease {
	if !IsReleaseRule(rule) {
		return nil
	}
	parts := strings.SplitN(strings.TrimPrefix(rule, releasePrefix), releaseSep, 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return nil
	}
	return &aiops.SyncedRelease{Origin: parts[0], App: parts[1], Revision: parts[2]}
}

// NodeRule 节点不就绪或重启时，对象在这台节点上的事件（与节点自己那一起）归组的规则
func NodeRule(node string) string { return nodePrefix + node }

// IsNodeRule 是不是节点组的规则
func IsNodeRule(rule string) bool { return strings.HasPrefix(rule, nodePrefix) }

// NodeOf 节点组的规则是哪台节点；不是节点组的规则时 ok 为假
func NodeOf(rule string) (string, bool) {
	if !IsNodeRule(rule) {
		return "", false
	}
	return strings.TrimPrefix(rule, nodePrefix), true
}

// AnchorOf 节点组里这一起是不是节点自己那一起（代表）：主体就是规则里的节点
func AnchorOf(rule, subject string) bool {
	node, ok := NodeOf(rule)
	return ok && subject == aiops.EntityKey("", "node", node)
}

// ReplicaRule 风险状态机开的事件按「同一组副本先后出同样的事」归组的规则：命名空间、是谁的副本、信号、原因、容器名；
// 认不出是谁的副本、信号或容器名时为空串（不归组）
func ReplicaRule(namespace, owner, signal, reason, container string) string {
	if owner == "" || signal == "" || container == "" {
		return ""
	}
	return replicaPrefix + namespace + "/" + owner + "/" + signal + "/" + reason + "/" + container
}

// RestoredReplicaRule 规则落库之前归进副本组的事件重启后放回时的规则：只认得出是副本组（通知照副本组写）。
// 之后开立的事件的规则存在库里（aiops_incidents.cogroup_rule），放回时用存下的那一条
const RestoredReplicaRule = replicaPrefix

// IsReplicaRule 是不是副本组的规则
func IsReplicaRule(rule string) bool { return strings.HasPrefix(rule, replicaPrefix) }

// KindOf 规则对应的组的种类（model.CoGroupKind*）
func KindOf(rule string) string {
	switch {
	case IsReplicaRule(rule):
		return model.CoGroupKindReplicas
	case IsNodeRule(rule):
		return model.CoGroupKindNode
	case IsReleaseRule(rule):
		return model.CoGroupKindRelease
	case IsOneCauseRule(rule):
		return oneCauseKind(rule)
	}
	return model.CoGroupKindSimultaneous
}

// RuleOf 一起事件是哪条检测开的：自带检测 detector:<项>，告警条件 condition:<编号>；系统自己发现的为空串（不归组）
func RuleOf(source, conditionID, detectorKey string) string {
	switch {
	case source == database.IncidentSourceDetector && detectorKey != "":
		return "detector:" + detectorKey
	case source == database.IncidentSourceCondition && conditionID != "":
		return "condition:" + conditionID
	}
	return ""
}

// Opened 一起开立的事件
type Opened struct {
	IncidentID string
	ClusterID  string
	Rule       string // RuleOf；空串不归组
	Subject    string
	OpenedAt   time.Time // 开立的时刻（不是异常的起点）
	GroupID    string    // 属于哪一组（= 代表的事件号）；不在组里为空串
	Anchor     bool      // 节点组里节点自己那一起（AnchorOf）：固定当代表
	// Workload 主体是服务时它背后的工作负载，别的为空：一个工作负载与它自己的服务凑不成「同一次发布带出的几起」
	Workload string
}

// Change 一次开立带来的归组变化：哪一组、这次新归进去的事件（组刚组成时含之前开立的几起，按开立先后）与它们的主体
type Change struct {
	GroupID  string
	Assigned []string
	Subjects []string // 与 Assigned 一一对应
}

// Hold 自动调查等到什么时候再定：Until 为零 = 不用等。GroupID 非空时这一起在组里，Representative 表示它是不是代表，
// Kind 是哪一种组（model.CoGroupKind*）
type Hold struct {
	Until          time.Time
	GroupID        string
	Representative bool
	Kind           string
}

// Tracker 窗口内开立的同类事件与没关闭的事件属于哪一组（并发安全）
type Tracker struct {
	mu      sync.Mutex
	recent  map[string][]*Opened // 集群 + 检测 → 窗口内开立的（按开立先后）
	groupOf map[string]string    // 事件号 → 组（没关闭的）
	repAt   map[string]time.Time // 组 → 代表开立的时刻
	ruleOf  map[string]string    // 组 → 规则（窗口与代表等多久按它）
	// exclude 组成或加入时不算进来的事件（已挂到因果源头下的）；nil = 都算
	exclude func(clusterID, incidentID string) bool
}

// SetExclude 组成或加入时不算进来的事件（如已挂到因果源头下的）；在开始记之前设置
func (t *Tracker) SetExclude(fn func(clusterID, incidentID string) bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.exclude = fn
}

func (t *Tracker) excluded(o *Opened) bool {
	return t.exclude != nil && t.exclude(o.ClusterID, o.IncidentID)
}

// NewTracker 创建一个空的 Tracker
func NewTracker() *Tracker {
	return &Tracker{recent: map[string][]*Opened{}, groupOf: map[string]string{}, repAt: map[string]time.Time{}, ruleOf: map[string]string{}}
}

func bucketOf(o Opened) string { return o.ClusterID + "\x00" + o.Rule }

// Observe 记下一起新开立的事件，返回它带来的归组变化（没有变化为 nil）
func (t *Tracker) Observe(o Opened) *Change {
	if o.Rule == "" || o.IncidentID == "" {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	key := bucketOf(o)
	lim := limitsOf(o.Rule)
	t.prune(key, o.OpenedAt, lim.window)
	if lim.anchored {
		return t.observeAnchored(key, o, lim)
	}
	entry := o
	entry.GroupID = ""
	list := append(t.recent[key], &entry)
	t.recent[key] = list
	if t.excluded(&entry) {
		return nil
	}

	// 窗口内已有一组：加入（代表开立后窗口之内）
	for _, other := range list {
		if other.GroupID != "" && entry.OpenedAt.Sub(t.repAt[other.GroupID]) <= lim.window {
			t.assign(&entry, other.GroupID)
			return &Change{GroupID: other.GroupID, Assigned: []string{entry.IncidentID}, Subjects: []string{entry.Subject}}
		}
	}
	// 还不在任何组里的、与它相隔不超过窗口的（都不晚于它，彼此相隔也不超过窗口）凑够数：组成一组
	var members []*Opened
	for _, other := range list {
		if other.GroupID == "" && !other.OpenedAt.After(entry.OpenedAt) && entry.OpenedAt.Sub(other.OpenedAt) <= lim.window && !t.excluded(other) {
			members = append(members, other)
		}
	}
	if len(members) < lim.min || IsReleaseRule(o.Rule) && distinct(members) < lim.min {
		return nil
	}
	sortOpened(members)
	rep := members[0]
	t.repAt[rep.IncidentID] = rep.OpenedAt
	t.ruleOf[rep.IncidentID] = o.Rule
	change := &Change{GroupID: rep.IncidentID}
	for _, m := range members {
		t.assign(m, rep.IncidentID)
		change.Assigned = append(change.Assigned, m.IncidentID)
		change.Subjects = append(change.Subjects, m.Subject)
	}
	return change
}

// observeAnchored 节点组：代表固定是节点那一起，不论谁先开立；已挂到因果源头下的也归进来（源头也在这台节点上）。
// 同一起再来（节点那一起复发）只更新开立时刻，窗口从复发起算
func (t *Tracker) observeAnchored(key string, o Opened, lim limits) *Change {
	list := t.recent[key]
	var entry *Opened
	for _, other := range list {
		if other.IncidentID == o.IncidentID {
			entry = other
			entry.OpenedAt = o.OpenedAt
			if entry.GroupID == entry.IncidentID {
				t.repAt[entry.GroupID] = o.OpenedAt
			}
		}
	}
	if entry == nil {
		e := o
		e.GroupID = t.groupOf[o.IncidentID] // 窗口外被清掉、又来了的（节点那一起复发）：还没关闭就仍在原组
		if e.GroupID == e.IncidentID {
			t.repAt[e.GroupID] = o.OpenedAt
		}
		entry = &e
		t.recent[key] = append(list, entry)
	}
	near := func(a, b *Opened) bool { return absDuration(a.OpenedAt.Sub(b.OpenedAt)) <= lim.window }
	if !entry.Anchor {
		var anchor *Opened
		for _, other := range t.recent[key] {
			if other.Anchor && near(other, entry) && (anchor == nil || other.OpenedAt.After(anchor.OpenedAt)) {
				anchor = other
			}
		}
		if anchor == nil || entry.GroupID == anchor.IncidentID {
			return nil
		}
		change := &Change{GroupID: anchor.IncidentID}
		if anchor.GroupID != anchor.IncidentID {
			t.formAnchored(anchor, o.Rule, change)
		}
		t.assign(entry, anchor.IncidentID)
		change.Assigned, change.Subjects = append(change.Assigned, entry.IncidentID), append(change.Subjects, entry.Subject)
		return change
	}
	var members []*Opened
	for _, other := range t.recent[key] {
		if other != entry && !other.Anchor && other.GroupID == "" && near(other, entry) {
			members = append(members, other)
		}
	}
	if len(members) == 0 {
		return nil
	}
	sortOpened(members)
	change := &Change{GroupID: entry.IncidentID}
	if entry.GroupID != entry.IncidentID {
		t.formAnchored(entry, o.Rule, change)
	}
	for _, m := range members {
		t.assign(m, entry.IncidentID)
		change.Assigned, change.Subjects = append(change.Assigned, m.IncidentID), append(change.Subjects, m.Subject)
	}
	return change
}

// formAnchored 节点那一起成为代表（排在这次归组的第一个）
func (t *Tracker) formAnchored(anchor *Opened, rule string, change *Change) {
	t.repAt[anchor.IncidentID] = anchor.OpenedAt
	t.ruleOf[anchor.IncidentID] = rule
	t.assign(anchor, anchor.IncidentID)
	change.Assigned, change.Subjects = append(change.Assigned, anchor.IncidentID), append(change.Subjects, anchor.Subject)
}

func (t *Tracker) assign(o *Opened, groupID string) {
	o.GroupID = groupID
	t.groupOf[o.IncidentID] = groupID
}

// prune 去掉开立早于 now − 窗口两倍的（再也影响不到新开立的事件：加入只看代表开立后窗口之内，组成只看窗口之内）
func (t *Tracker) prune(key string, now time.Time, window time.Duration) {
	list := t.recent[key]
	kept := list[:0]
	for _, o := range list {
		if now.Sub(o.OpenedAt) <= 2*window {
			kept = append(kept, o)
		}
	}
	t.recent[key] = kept
}

// sortOpened 按开立先后，同一时刻按主体键、再按事件号
func sortOpened(list []*Opened) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if !a.OpenedAt.Equal(b.OpenedAt) {
			return a.OpenedAt.Before(b.OpenedAt)
		}
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.IncidentID < b.IncidentID
	})
}

// Release 事件关闭：不再记着它属于哪一组（组的关系在库里），返回它原来所在的组（不在组里为空串）
func (t *Tracker) Release(incidentID string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	group := t.groupOf[incidentID]
	delete(t.groupOf, incidentID)
	return group
}

// Restore 启动时从库里放回：近期开立的（窗口判断用）与没关闭的事件属于哪一组
func (t *Tracker) Restore(rows []Opened) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, row := range rows {
		if row.GroupID != "" {
			t.groupOf[row.IncidentID] = row.GroupID
			if row.GroupID == row.IncidentID {
				t.repAt[row.GroupID] = row.OpenedAt
				t.ruleOf[row.GroupID] = row.Rule
			}
		}
		if row.Rule == "" {
			continue
		}
		entry := row
		t.recent[bucketOf(row)] = append(t.recent[bucketOf(row)], &entry)
	}
	for key, list := range t.recent {
		sortOpened(list)
		t.recent[key] = list
	}
}

// Hold 这一起的自动调查等到什么时候再定：
//   - 在组里、是代表：等到代表开立后窗口结束（之后加入的也在这次调查里）
//   - 在组里、不是代表：不用等（不自动调查）
//   - 不在组里、窗口内有还没归组的同类：等到它自己开立后窗口结束（那时它在不在组里、是不是代表都定了）
//   - 只有它自己：等 settle（同一轮判断一起开立的还在路上）
//
// 不认识的事件（不是检测开的、或已经出了窗口）不用等
func (t *Tracker) Hold(incidentID string) Hold {
	t.mu.Lock()
	defer t.mu.Unlock()
	if g := t.groupOf[incidentID]; g != "" {
		kind := ""
		if rule, ok := t.ruleOf[g]; ok {
			kind = KindOf(rule)
		}
		if g == incidentID {
			if IsOneCauseRule(t.ruleOf[g]) {
				return Hold{Until: t.repAt[g].Add(oneCauseWait), GroupID: g, Representative: true, Kind: kind}
			}
			if lim := limitsOf(t.ruleOf[g]); lim.anchored {
				return Hold{Until: t.repAt[g].Add(lim.wait), GroupID: g, Representative: true, Kind: kind}
			} else if lim.waitWindow {
				return Hold{Until: t.repAt[g].Add(lim.window), GroupID: g, Representative: true, Kind: kind}
			}
			return Hold{Until: t.repAt[g].Add(settle), GroupID: g, Representative: true, Kind: kind}
		}
		return Hold{GroupID: g, Kind: kind}
	}
	for _, list := range t.recent {
		for _, o := range list {
			if o.IncidentID != incidentID {
				continue
			}
			lim := limitsOf(o.Rule)
			if lim.anchored {
				return Hold{Until: o.OpenedAt.Add(lim.wait)}
			}
			for _, other := range list {
				if lim.waitWindow && other != o && other.GroupID == "" && absDuration(other.OpenedAt.Sub(o.OpenedAt)) <= lim.window {
					return Hold{Until: o.OpenedAt.Add(lim.window)}
				}
			}
			return Hold{Until: o.OpenedAt.Add(settle)}
		}
	}
	return Hold{}
}
