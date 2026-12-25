package aiops

import (
	"slices"
	"time"
)

// RepeatRule 「反复出现」怎么算
type RepeatRule struct {
	Min   int           // 看的那段时间里至少几次
	Again time.Duration // 最近这么久里又出过
}

// IncidentRepeat 同一个对象的同一种事在看的那段时间里出过几次
type IncidentRepeat struct {
	// Times 出过几次：各起，加上一起里自己好了又坏过的
	Times int `json:"times"`
	// PreviousAt 上一起什么时候开始的；都在同一起里时为 null
	PreviousAt *time.Time `json:"previousAt"`
}

// RepeatedObject 反复出现的一个对象（的一种事）：列表里只列最近的那一起
type RepeatedObject struct {
	IncidentID string
	Repeat     IncidentRepeat
}

// Matter 是哪一种事：种类，「其余」里各类信号是各的事；没有记下为空串
func (w *IncidentWhat) Matter() string {
	switch {
	case w == nil:
		return ""
	case w.Kind == WhatSignal:
		return w.Kind + "/" + w.Signal
	}
	return w.Kind
}

// RepeatedOf 从一段时间里的各起挑出反复出现的：同一个对象的同一种事够 rule.Min 次，且最近 rule.Again 里又出过；
// 一个对象的一种事一行，最近出过的在前。计划内的不算
func RepeatedOf(list []*Incident, rule RepeatRule, now time.Time) []RepeatedObject {
	type matter struct{ cluster, subject, kind string }
	sorted := slices.Clone(list)
	slices.SortStableFunc(sorted, func(a, b *Incident) int { return b.StartedAt.Compare(a.StartedAt) })
	var order []matter
	rows := map[matter]*RepeatedObject{}
	lastAt := map[matter]time.Time{}
	for _, inc := range sorted {
		if inc.IsExpected() {
			continue
		}
		key := matter{cluster: inc.ClusterID, subject: inc.Subject, kind: inc.What.Matter()}
		row := rows[key]
		if row == nil {
			row = &RepeatedObject{IncidentID: inc.ID}
			rows[key] = row
			order = append(order, key)
		} else if row.Repeat.PreviousAt == nil {
			at := inc.StartedAt
			row.Repeat.PreviousAt = &at
		}
		row.Repeat.Times += 1 + inc.Recurrence
		if inc.LastActiveAt.After(lastAt[key]) {
			lastAt[key] = inc.LastActiveAt
		}
	}
	out := []RepeatedObject{}
	for _, key := range order {
		if row := rows[key]; row.Repeat.Times >= rule.Min && now.Sub(lastAt[key]) <= rule.Again {
			out = append(out, *row)
		}
	}
	return out
}
