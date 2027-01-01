package aiops

import (
	"encoding/json"
	"slices"
	"time"
)

// Happened 「出了什么事」知道的几样：坏了、又坏了、更坏了的那一刻由引擎补齐，通知照它写，也随事件落库；
// 事件列表、详情、总览从库里的这一份写同一句（IncidentWhat）
type Happened struct {
	// At 里面的数是什么时候的
	At         time.Time         `json:"at"`
	Problem    *IncidentProblem  `json:"problem,omitempty"`
	MemoryKill *MemoryKill       `json:"memoryKill,omitempty"`
	Condition  *ConditionTrigger `json:"condition,omitempty"`
	Detector   *DetectorTrigger  `json:"detector,omitempty"`
	Serving    *WorkloadReplicas `json:"serving,omitempty"`
	Behind     *EntryBehind      `json:"behind,omitempty"`
	// Raised 说的是变重的那一次
	Raised bool `json:"raised,omitempty"`
}

// HappenedOf 一次变化说的是什么事；关闭、恢复一类的变化不说这个，为 nil
func HappenedOf(t IncidentTransition) *Happened {
	h := &Happened{At: t.At, Problem: t.Problem, MemoryKill: t.MemoryKill, Condition: t.Condition, Detector: t.Detector, Serving: t.Serving, Behind: t.Behind,
		Raised: t.Kind == TransitionSeverityRaised}
	if h.empty() {
		return nil
	}
	return h
}

func (h *Happened) empty() bool {
	return h == nil || h.Problem == nil && h.MemoryKill == nil && h.Condition == nil && h.Detector == nil && h.Serving == nil
}

// HappenedRecord 随事件存着的两份：最近一次的、最重的那一次的。还没好时说现在怎样，好了之后说最重时怎样
type HappenedRecord struct {
	Latest *Happened `json:"latest,omitempty"`
	Worst  *Happened `json:"worst,omitempty"`
}

// JSON 存库用；没有内容为空串。内存曲线不存（证据里有一份）
func (r HappenedRecord) JSON() string {
	if r.Latest == nil && r.Worst == nil {
		return ""
	}
	raw, err := json.Marshal(HappenedRecord{Latest: r.Latest.withoutCurve(), Worst: r.Worst.withoutCurve()})
	if err != nil {
		return ""
	}
	return string(raw)
}

func (h *Happened) withoutCurve() *Happened {
	if h == nil || h.Problem == nil || h.Problem.Memory == nil {
		return h
	}
	out, problem, memory := *h, *h.Problem, *h.Problem.Memory
	memory.Curve = MemoryCurve{}
	problem.Memory, out.Problem = &memory, &problem
	return &out
}

// ParseHappenedRecord 读回存着的；空串、读不了的为空的一份
func ParseHappenedRecord(stored string) HappenedRecord {
	r := HappenedRecord{}
	if stored == "" || json.Unmarshal([]byte(stored), &r) != nil {
		return HappenedRecord{}
	}
	return r
}

// Changed 又坏了、更坏了：最近的换成这一次；同一种问题、这一次没有原来重的，最重的留着
func (r HappenedRecord) Changed(h *Happened) HappenedRecord {
	if h.empty() {
		return r
	}
	if !r.Worst.sameKind(h) || !r.Worst.worseThan(h) {
		r.Worst = h
	}
	r.Latest = h
	return r
}

// Seen 一轮评估里又看了一眼：最近的换成现在的，比记着的重就换掉最重的；换成了别的问题的要等一次变化才算，这里不动
func (r HappenedRecord) Seen(h *Happened) (HappenedRecord, bool) {
	if h.empty() || r.Latest == nil {
		return r, false
	}
	now := *h // 入口背后、内存被终止这几样只在变化时补：沿用
	now.MemoryKill, now.Behind, now.Raised = r.Latest.MemoryKill, r.Latest.Behind, r.Latest.Raised
	now.keepOperation(r.Latest)
	if !r.Latest.sameKind(&now) || WhatOf(&now).Number.backToUsual() { // 这一刻回到了平时、事件还没好：留着坏的那一次的数
		return r, false
	}
	heavier := now.worseThan(r.Worst)
	if !heavier && !now.differs(r.Latest) {
		return r, false
	}
	r.Latest = &now
	if heavier && r.Worst.sameKind(&now) {
		r.Worst = &now
	}
	return r, true
}

// keepOperation 这一轮说不出主要是哪个接口（数在线上下晃、主控刚重启）、上一次说得出的：沿用上一次的
func (h *Happened) keepOperation(was *Happened) {
	if h.Problem == nil || h.Problem.Usual == nil || h.Problem.Usual.Operation != nil || was.Problem == nil || was.Problem.Usual == nil ||
		was.Problem.Usual.Operation == nil || was.Problem.Signal != h.Problem.Signal || was.Problem.Usual.OnlyOperation != h.Problem.Usual.OnlyOperation {
		return
	}
	problem, usual := *h.Problem, *h.Problem.Usual
	usual.Operation, problem.Usual, h.Problem = was.Problem.Usual.Operation, &usual, &problem
}

// sameKind 说的是不是同一种问题
func (h *Happened) sameKind(o *Happened) bool {
	if h == nil || o == nil {
		return false
	}
	a, b := WhatOf(h), WhatOf(o)
	return a.Kind == b.Kind && a.Signal == b.Signal && (a.Number == nil) == (b.Number == nil) && (a.Number == nil || a.Number.Unit == b.Number.Unit)
}

// worseThan 同一种问题里这一份更重：断的副本更多；整个服务都慢了比只有一个接口慢更重（两边的数不是同一样东西的，不拿来比）；
// 都一样时数更坏（请求量是越少越坏）
func (h *Happened) worseThan(o *Happened) bool {
	if h == nil || o == nil {
		return h != nil
	}
	if left, was := h.left(), o.left(); left != was {
		return left < was
	}
	if one, other := WhatOf(h).OnlyOperation, WhatOf(o).OnlyOperation; one != other {
		return other
	}
	a, b := WhatOf(h).Number, WhatOf(o).Number
	if a == nil || b == nil || a.Now == nil || b.Now == nil || a.Unit != b.Unit {
		return false
	}
	if a.Unit == UsualPerMinute {
		return *a.Now < *b.Now
	}
	return *a.Now > *b.Now
}

// Down 说的是工作负载，它现在断着副本
func (h *Happened) Down() bool {
	return h != nil && h.Serving != nil && h.Serving.Available < h.Serving.Desired
}

// left 还剩几个副本能用；不知道的当作都在
func (h *Happened) left() int {
	if h.Serving == nil || h.Serving.Desired <= 0 {
		return 1 << 30
	}
	return h.Serving.Available
}

// differs 写成的那几样有没有不同（时刻不算）
func (h *Happened) differs(o *Happened) bool {
	if o == nil {
		return true
	}
	a, b := WhatOf(h), WhatOf(o)
	b.At = a.At
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return !slices.Equal(x, y)
}
