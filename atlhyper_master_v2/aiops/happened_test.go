package aiops

import (
	"testing"
	"time"
)

func failing(at time.Time, now float64, available int) *Happened {
	usual := 0.1
	return &Happened{At: at, Problem: &IncidentProblem{Signal: SignalAPMErrors, Level: &SignalLevel{Unit: UsualPercent, Now: now, Usual: &usual}},
		Serving: &WorkloadReplicas{Desired: 3, Available: available}}
}

// 最近的一直跟着现在，最重的只往重里换；存进库再读回来一样
func TestHappenedRecord_KeepsTheWorst(t *testing.T) {
	at := time.Date(2026, 1, 8, 4, 0, 0, 0, time.UTC)
	r := HappenedRecord{}.Changed(failing(at, 12, 3))
	r, changed := r.Seen(failing(at.Add(time.Minute), 40, 3))
	if !changed {
		t.Fatal("数变大了，要跟上")
	}
	r, changed = r.Seen(failing(at.Add(2*time.Minute), 9, 3))
	if !changed {
		t.Fatal("数变小了，最近的也要跟上")
	}
	if _, changed = r.Seen(failing(at.Add(3*time.Minute), 9, 3)); changed {
		t.Fatal("没变就不用再写库")
	}
	back := ParseHappenedRecord(r.JSON())
	if now, worst := *WhatOf(back.Latest).Number.Now, *WhatOf(back.Worst).Number.Now; now != 9 || worst != 40 {
		t.Fatalf("现在 %v、最重 %v", now, worst)
	}
	r, _ = r.Seen(failing(at.Add(4*time.Minute), 9, 1))
	if WhatOf(r.Worst).Replicas.Down != 2 {
		t.Fatal("断的副本多了比数更重")
	}
	other := &Happened{At: at, Problem: &IncidentProblem{Signal: SignalContainerCrash, Reason: "CrashLoopBackOff"}}
	if _, changed = r.Seen(other); changed {
		t.Fatal("换成了别的问题，要等一次变化才算")
	}
	if got := WhatOf(r.Changed(other).Worst).Kind; got != WhatContainer {
		t.Fatalf("变重时说的是新的问题：%s", got)
	}
}

// 变重的那一刻带着内存被终止的，说内存；之后每分钟再看时沿用
func TestHappenedRecord_MemoryKillStays(t *testing.T) {
	at := time.Date(2026, 1, 8, 4, 0, 0, 0, time.UTC)
	restarts := func(at time.Time) *Happened {
		return &Happened{At: at, Problem: &IncidentProblem{Signal: SignalRestarts}, Serving: &WorkloadReplicas{Desired: 2, Available: 1}}
	}
	h := restarts(at)
	h.MemoryKill, h.Raised = &MemoryKill{Container: "checkout", Limit: "512Mi"}, true
	r := HappenedRecord{}.Changed(h)
	later := restarts(at.Add(time.Minute))
	later.Serving.Available = 0
	r, changed := r.Seen(later)
	if w := WhatOf(r.Latest); !changed || w.Kind != WhatMemoryKilled || w.Replicas.Down != 2 {
		t.Fatalf("%+v", w)
	}
}

// 事件还没好、数却回到了平时以内的那几分钟：标题留着坏的那一次的数，不写成「变慢：44 毫秒，平时最多 64 毫秒」
func TestHappenedRecord_BackToUsualKeepsTheBadNumber(t *testing.T) {
	at := time.Date(2026, 1, 8, 4, 0, 0, 0, time.UTC)
	r := HappenedRecord{}.Changed(failing(at, 12, 3))
	r, changed := r.Seen(failing(at.Add(time.Minute), 0.1, 3))
	if changed || *WhatOf(r.Latest).Number.Now != 12 {
		t.Fatalf("%+v", WhatOf(r.Latest).Number)
	}
}

func TestWhatNumber_BackToUsual(t *testing.T) {
	number := func(unit UsualUnit, bound string, now, usual float64) *WhatNumber {
		return &WhatNumber{Unit: unit, Bound: bound, Now: &now, Usual: &usual}
	}
	for name, c := range map[string]struct {
		n    *WhatNumber
		want bool
	}{
		"延迟在平时最多以内": {number(UsualMs, UsualMost, 57, 64), true},
		"延迟还高":      {number(UsualMs, UsualMost, 400, 64), false},
		"请求量回来了":    {number(UsualPerMinute, UsualLeast, 60, 50), true},
		"请求量还少":     {number(UsualPerMinute, UsualLeast, 5, 50), false},
		"每秒请求数多少都算": {number(UsualPerSecond, UsualAbout, 1, 9), false},
		"没有数":       {nil, false},
	} {
		if got := c.n.backToUsual(); got != c.want {
			t.Errorf("%s：%v", name, got)
		}
	}
}
