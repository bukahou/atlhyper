package aiops

import (
	"errors"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/wording"
)

// new_usual.go 「就当新的平时」：「持续变差」开的事件一直没回来，人认了，这一起就此收掉，之后按认下的水平判

const (
	// NewUsualAfter 一直没回来满这么久才能认；重复提醒也从这时起改成一天一次
	NewUsualAfter = 24 * time.Hour
	// NewUsualLasts 认下满这么久自己失效：前几天同一时刻里已经都是新的水平，不用再记着
	NewUsualLasts = 7 * 24 * time.Hour
)

// 认下的一项怎么不算数的（NewUsual.EndReason）；还算数时为空串
const (
	NewUsualReturned = "returned" // 自己回到了原来的水平：再变差按原来的平时算
	NewUsualExpired  = "expired"  // 满 NewUsualLasts
	NewUsualUndone   = "undone"   // 人撤回了
)

// NewUsual 一个服务的一项（错误率、延迟、请求数、错误日志）被人认作了新的平时
type NewUsual struct {
	ID         int64
	ClusterID  string
	ServiceKey string // 服务键（按它读统计）
	EntityKey  string // 落在哪个实体上
	Metric     string // MetricSustained*
	IncidentID string // 从哪一起认的
	// Numbers 认的那一刻的几个数：Now 就是认下的水平，Since 是从什么时候起变差的
	Numbers WorseThanUsual
	// P99Ms 延迟：认的那一刻的 P99（P99 过线那一条按它比）；其余为 0
	P99Ms      float64
	AcceptedBy string
	AcceptedAt time.Time
	EndedAt    time.Time // 不算数了的时刻；还算数时为零
	EndReason  string
	EndedBy    string // 撤回的人
}

// 认不了、撤不了的原因
var (
	ErrNewUsualNotLive    = errors.New("事件已经不在进行中")
	ErrNewUsualNotYet     = errors.New("一直没回来还不满一天，还不能认")
	ErrNewUsualNothing    = errors.New("这起事件现在没有比平时差的服务指标")
	ErrNewUsualOthers     = errors.New("这起事件里还有别的问题没好")
	ErrNewUsualChanged    = errors.New("变差的几项和看到的不一样了")
	ErrNewUsualNotInForce = errors.New("已经不算数了，不用撤回")
	ErrNewUsualBuiltOn    = errors.New("之后又在它上面认过一次，先撤回后面那一次")
)

// 「就当新的平时」一栏的状态（IncidentNewUsual.Status）
const (
	NewUsualStatusWaiting   = "waiting"   // 还不满一天
	NewUsualStatusAvailable = "available" // 能认
	NewUsualStatusBlocked   = "blocked"   // 满了一天，但这一起里还有别的问题没好
	NewUsualStatusAccepted  = "accepted"  // 认过了，还算数
	NewUsualStatusEnded     = "ended"     // 认过了，已经不算数（各项见 Items 的 EndReason）
)

// 看的人能做的（IncidentNewUsual.Action）
const (
	NewUsualActionAccept = "accept"
	NewUsualActionUndo   = "undo"
)

// IncidentNewUsual 事件页「就当新的平时」一栏；不是「持续变差」的事件为 null
type IncidentNewUsual struct {
	Status string `json:"status"`
	// Action 看的人现在能点的：accept / undo；没有（没到时候、认不了、没有处理事件的权限）为空串
	Action string `json:"action"`
	// Items 能认的是现在变差的全部几项；认过了的是认下的那几项
	Items []NewUsualItem `json:"items"`
	// Since 还没认的：能认的几项里最早的从什么时候起一直这样；认过了的为 null（各项的写在 Items 里）
	Since *time.Time `json:"since"`
	// AvailableAt waiting：到什么时候能认
	AvailableAt *time.Time `json:"availableAt"`
	// Blockers blocked：还没好的是哪几种问题（与证据的 signal 同一套）
	Blockers []string `json:"blockers"`
	// AcceptedBy / AcceptedAt 谁、什么时候认的；看的人没有看操作人的权限时 AcceptedBy 为空串
	AcceptedBy string     `json:"acceptedBy"`
	AcceptedAt *time.Time `json:"acceptedAt"`
	// Until 认下的到什么时候自己失效；只在还算数时给
	Until *time.Time `json:"until"`
	// UndoneBy / EndedAt 已经不算数的：什么时候起、谁撤回的（不是撤回的为空串）
	UndoneBy string     `json:"undoneBy"`
	EndedAt  *time.Time `json:"endedAt"`
}

// NewUsualItem 一项
type NewUsualItem struct {
	EntityKey string `json:"entityKey"`
	Metric    string `json:"metric"` // MetricSustained*
	// Usual 几个数：现在多少（认过了的是认下的水平）、平时多少、从什么时候起
	Usual WorseThanUsual `json:"usual"`
	// EndReason 认过了、已经不算数的：returned / expired / undone；还算数、还没认的为空串
	EndReason string `json:"endReason"`
}

// NewUsualDetail 时间线里认下、撤回那一条的内容
type NewUsualDetail struct {
	Actor string         `json:"actor"`
	Items []NewUsualItem `json:"items"`
}

// NewUsualKey 认的是哪一项：提交的人看到的那几项
type NewUsualKey struct {
	EntityKey string `json:"entityKey"`
	Metric    string `json:"metric"`
	Operation string `json:"operation,omitempty"` // 说的只是一个接口时是哪一个（WorseThanUsual.Alone）
}

// Key 这一项是哪一项
func (i NewUsualItem) Key() NewUsualKey {
	return NewUsualKey{EntityKey: i.EntityKey, Metric: i.Metric, Operation: i.Usual.Alone()}
}

// SeenAll 现在的几项提交的人是不是都看到过（后来又多出来的不能替他认）
func SeenAll(now []NewUsualItem, seen []NewUsualKey) bool {
	return !slices.ContainsFunc(now, func(i NewUsualItem) bool { return !slices.Contains(seen, i.Key()) })
}

// ItemOf 认下的一项给人看的样子
func (n *NewUsual) ItemOf() NewUsualItem {
	return NewUsualItem{EntityKey: n.EntityKey, Metric: n.Metric, Usual: n.Numbers, EndReason: n.EndReason}
}

// LevelsIn 几项各是多少，一种语言：「P95 480 毫秒，错误率 5%」
func LevelsIn(c *wording.Copy, items []NewUsualItem) string {
	parts := make([]string, len(items))
	for i := range items {
		parts[i] = items[i].Usual.LevelIn(c)
	}
	return strings.Join(parts, c.Summary.WorseSep)
}

// LevelsText 同 LevelsIn，用默认语言（给模型看的）
func LevelsText(items []NewUsualItem) string { return LevelsIn(wording.Of(wording.Default), items) }

// InForce 还算数
func (n *NewUsual) InForce() bool { return n.EndReason == "" }

// ViewOfNewUsual 认过了的那几项在事件页上的样子；一项都没有为 nil
func ViewOfNewUsual(rows []NewUsual) *IncidentNewUsual {
	if len(rows) == 0 {
		return nil
	}
	first := rows[0]
	acceptedAt := first.AcceptedAt
	v := &IncidentNewUsual{Status: NewUsualStatusEnded, Items: []NewUsualItem{}, Blockers: []string{}, AcceptedBy: first.AcceptedBy, AcceptedAt: &acceptedAt}
	var ended time.Time
	for i := range rows {
		v.Items = append(v.Items, rows[i].ItemOf())
		if rows[i].InForce() {
			v.Status = NewUsualStatusAccepted
		} else if rows[i].EndedAt.After(ended) {
			ended, v.UndoneBy = rows[i].EndedAt, rows[i].EndedBy
		}
	}
	if v.Status == NewUsualStatusAccepted {
		until := acceptedAt.Add(NewUsualLasts)
		v.Until, v.UndoneBy = &until, ""
		return v
	}
	v.EndedAt = &ended
	return v
}

// OfferNewUsual 还在进行的一起能不能认：items 是现在变差的几项，others 是这一起里别的还没好的问题。没有变差的几项时为 nil
func OfferNewUsual(items []NewUsualItem, others []string, now time.Time) *IncidentNewUsual {
	if len(items) == 0 {
		return nil
	}
	v := &IncidentNewUsual{Status: NewUsualStatusAvailable, Items: items, Blockers: []string{}}
	since := items[0].Usual.Since
	for _, i := range items[1:] {
		if i.Usual.Since.Before(since) {
			since = i.Usual.Since
		}
	}
	v.Since = &since
	switch at := since.Add(NewUsualAfter); {
	case now.Before(at):
		v.Status, v.AvailableAt = NewUsualStatusWaiting, &at
	case len(others) > 0:
		v.Status, v.Blockers = NewUsualStatusBlocked, others
	}
	return v
}

// ForViewer 按看的人能不能处理事件填上能点的那一个的副本
func (v *IncidentNewUsual) ForViewer(canManage bool) *IncidentNewUsual {
	if v == nil {
		return nil
	}
	cp := *v
	cp.Action = ""
	switch {
	case !canManage:
	case v.Status == NewUsualStatusAvailable:
		cp.Action = NewUsualActionAccept
	case v.Status == NewUsualStatusAccepted:
		cp.Action = NewUsualActionUndo
	}
	return &cp
}
