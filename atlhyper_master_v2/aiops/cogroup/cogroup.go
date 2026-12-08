// Package cogroup 同一时刻一起出问题的事件归成一组：同一个集群、同一条检测（同一项自带检测，或同一条告警条件）、
// 开立时间彼此相隔不超过 model.CoGroupWindowSeconds 的事件达到 model.CoGroupMinIncidents 起，归成「同时发生的一组」。
// 组成之后，从代表开立起窗口内再开立的同类事件加入这一组。代表 = 最早开立的，同一时刻按主体键、再按事件号排（结果可重复）。
//
// 这只是「同时发生」，不是因果上的源头（拓扑归并的 Root 才是）：一组只调查一次、只起草一次复盘、通知合成一条，
// 各事件自己的生命周期不变。归组只看开立的那一刻。
//
// Tracker 只在内存里记着窗口内开立的同类事件与没关闭的事件属于哪一组；组的关系落库，重启时由调用方放回（Restore）
package cogroup

import (
	"sort"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
)

const (
	window = time.Duration(model.CoGroupWindowSeconds) * time.Second
	// settle 只有它自己时自动调查先等多久：同一轮判断里一起开立的事件是一条一条发出来的，等它们都到了再定
	settle = 5 * time.Second
)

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
}

// Change 一次开立带来的归组变化：哪一组、这次新归进去的事件（组刚组成时含之前开立的几起，按开立先后）与它们的主体
type Change struct {
	GroupID  string
	Assigned []string
	Subjects []string // 与 Assigned 一一对应
}

// Hold 自动调查等到什么时候再定：Until 为零 = 不用等。GroupID 非空时这一起在组里，Representative 表示它是不是代表
type Hold struct {
	Until          time.Time
	GroupID        string
	Representative bool
}

// Tracker 窗口内开立的同类事件与没关闭的事件属于哪一组（并发安全）
type Tracker struct {
	mu      sync.Mutex
	recent  map[string][]*Opened // 集群 + 检测 → 窗口内开立的（按开立先后）
	groupOf map[string]string    // 事件号 → 组（没关闭的）
	repAt   map[string]time.Time // 组 → 代表开立的时刻
}

// NewTracker 创建一个空的 Tracker
func NewTracker() *Tracker {
	return &Tracker{recent: map[string][]*Opened{}, groupOf: map[string]string{}, repAt: map[string]time.Time{}}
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
	t.prune(key, o.OpenedAt)
	entry := o
	entry.GroupID = ""
	list := append(t.recent[key], &entry)
	t.recent[key] = list

	// 窗口内已有一组：加入（代表开立后窗口之内）
	for _, other := range list {
		if other.GroupID != "" && entry.OpenedAt.Sub(t.repAt[other.GroupID]) <= window {
			t.assign(&entry, other.GroupID)
			return &Change{GroupID: other.GroupID, Assigned: []string{entry.IncidentID}, Subjects: []string{entry.Subject}}
		}
	}
	// 还不在任何组里的、与它相隔不超过窗口的（都不晚于它，彼此相隔也不超过窗口）凑够数：组成一组
	var members []*Opened
	for _, other := range list {
		if other.GroupID == "" && !other.OpenedAt.After(entry.OpenedAt) && entry.OpenedAt.Sub(other.OpenedAt) <= window {
			members = append(members, other)
		}
	}
	if len(members) < model.CoGroupMinIncidents {
		return nil
	}
	sortOpened(members)
	rep := members[0]
	t.repAt[rep.IncidentID] = rep.OpenedAt
	change := &Change{GroupID: rep.IncidentID}
	for _, m := range members {
		t.assign(m, rep.IncidentID)
		change.Assigned = append(change.Assigned, m.IncidentID)
		change.Subjects = append(change.Subjects, m.Subject)
	}
	return change
}

func (t *Tracker) assign(o *Opened, groupID string) {
	o.GroupID = groupID
	t.groupOf[o.IncidentID] = groupID
}

// prune 去掉开立早于 now − 窗口两倍的（再也影响不到新开立的事件：加入只看代表开立后窗口之内，组成只看窗口之内）
func (t *Tracker) prune(key string, now time.Time) {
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

// GroupOf 没关闭的事件属于哪一组；不在组里（或不认识）为空串
func (t *Tracker) GroupOf(incidentID string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.groupOf[incidentID]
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
		if g == incidentID {
			return Hold{Until: t.repAt[g].Add(window), GroupID: g, Representative: true}
		}
		return Hold{GroupID: g}
	}
	for _, list := range t.recent {
		for _, o := range list {
			if o.IncidentID != incidentID {
				continue
			}
			for _, other := range list {
				if other != o && other.GroupID == "" && absDuration(other.OpenedAt.Sub(o.OpenedAt)) <= window {
					return Hold{Until: o.OpenedAt.Add(window)}
				}
			}
			return Hold{Until: o.OpenedAt.Add(settle)}
		}
	}
	return Hold{}
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}
