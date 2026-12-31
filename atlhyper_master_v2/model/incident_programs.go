package model

import (
	"slices"
	"time"

	"AtlHyper/model_v3/metrics"
)

// 事件页上的「主要是谁」：节点或外面的机器上 CPU、内存、磁盘出事时，开始那会儿谁在用。
// 程序名属于内容（programs.read），单独一个接口给；⛔ 不放进事件的详情、故障链与证据

// ProgramsNotCounted 这台机器的系统没有按程序记这一样
const ProgramsNotCounted ProgramsState = "not_counted"

// ProgramsFailed 这一次没有答上来
const ProgramsFailed ProgramsState = "failed"

// IncidentPrograms 一起事件开始那会儿谁在用；与用量无关的事件 Items 是空的
type IncidentPrograms struct {
	Items []IncidentUsage `json:"items"`
}

// UsageSpan 说的是哪一刻、哪一段
type UsageSpan string

const (
	UsageAtPeak UsageSpan = "peak"   // 开始前后几分钟里，整台用得最多的那一格
	UsageBefore UsageSpan = "before" // 开始之前一段时间的平均：盘是慢慢写满的
)

// IncidentUsage 一台节点或机器上的一样东西
type IncidentUsage struct {
	Host     string                  `json:"host"`
	Outside  bool                    `json:"outside"` // 不在 K8s 里的机器
	Resource metrics.ProgramResource `json:"resource"`
	// State 不是 ok 时说不出是谁，Total 与 Programs 是空的
	State ProgramsState `json:"state"`
	Span  UsageSpan     `json:"span"`
	// Total 整台一共；单位跟着 Resource，与 ProgramList 一样
	Total float64 `json:"total"`
	// Programs 前几个，多的在前；没有列出来的那些不在里面
	Programs []IncidentProgram `json:"programs"`
	// From、To 点过去看这台机器的哪一段
	From string `json:"from"`
	To   string `json:"to"`
}

// IncidentProgram 其中一个，各项的意思与 ProgramRow 一样
type IncidentProgram struct {
	Kind   string  `json:"kind"`
	Name   string  `json:"name"`
	Inside string  `json:"inside"`
	Value  float64 `json:"value"`
}

// Highest 整台用得最多的是哪一格；一格都没有、或都没有用的为 -1
func (l *ProgramList) Highest() int {
	highest := -1
	for i, total := range l.Total {
		if total > 0 && (highest < 0 || total > l.Total[highest]) {
			highest = i
		}
	}
	return highest
}

// NameFrom 填上是谁：peak 看最高的那一格，before 看整段的平均。最多 most 个，「其他」不算
func (u *IncidentUsage) NameFrom(usage *MachinePrograms, most int) {
	u.State = usage.State
	if usage.State != ProgramsOK {
		return
	}
	at := slices.IndexFunc(usage.Lists, func(l ProgramList) bool { return l.Resource == u.Resource })
	if at < 0 {
		u.State = ProgramsNoData
		if slices.Contains(usage.NotCounted, u.Resource) {
			u.State = ProgramsNotCounted
		}
		return
	}
	list := &usage.Lists[at]
	add := func(row ProgramRow, value float64) {
		if row.Kind != ProgramOther && value > 0 && len(u.Programs) < most {
			u.Programs = append(u.Programs, IncidentProgram{Kind: row.Kind, Name: row.Name, Inside: row.Inside, Value: value})
		}
	}
	if u.Span == UsageBefore {
		if len(list.Total) > 0 {
			u.Total = sumOf(list.Total) / float64(len(list.Total))
		}
		for _, row := range list.Rows { // 已经照整段的平均排好
			add(row, row.Value)
		}
		return
	}
	if highest := list.Highest(); highest >= 0 {
		u.Total = list.Total[highest]
		for _, i := range list.Order[highest] {
			add(list.Rows[i], list.Rows[i].Points[highest])
		}
	}
}

// NewIncidentUsage 一样东西，还没有问是谁在用
func NewIncidentUsage(host string, outside bool, resource metrics.ProgramResource, span UsageSpan, from, to time.Time) IncidentUsage {
	return IncidentUsage{Host: host, Outside: outside, Resource: resource, State: ProgramsFailed, Span: span, Programs: []IncidentProgram{},
		From: from.UTC().Format(time.RFC3339), To: to.UTC().Format(time.RFC3339)}
}
