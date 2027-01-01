package core

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// windowReading 第 i 轮（10 秒一轮，从 1 起）读到的服务统计：窗口里的请求数、失败数与最新 span 时间
type windowReading struct {
	spans, errors, latest int64
}

// runWindow 经真实的 Processor、引擎与状态机（临时 SQLite、固定时钟）跑 rounds 轮，read(i) 给第 i 轮的读数；
// runtime(i) 给这个服务运行时的最新值（nil = 不带）。返回这个服务上的事件变化（kind@从开始算的时刻）
func runWindow(t *testing.T, rounds int, read func(i int) windowReading, runtime func(i int) *apm.ServiceRuntimeNow) []string {
	t.Helper()
	changes, _ := runWindowTransitions(t, rounds, read, runtime)
	return changes
}

// runWindowTransitions 同 runWindow，另外返回这个服务上的各次事件变化本身
func runWindowTransitions(t *testing.T, rounds int, read func(i int) windowReading, runtime func(i int) *apm.ServiceRuntimeNow) ([]string, []aiops.IncidentTransition) {
	t.Helper()
	m := newMergeEngine(t)
	start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	m.clock = start
	m.scorer.SetClock(func() time.Time { return m.clock })
	m.engine.now = func() time.Time { return m.clock }
	var changes []string
	var transitions []aiops.IncidentTransition
	m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		if tr.SubjectKey == readingService {
			changes = append(changes, string(tr.Kind)+"@"+m.clock.Sub(start).String())
			transitions = append(transitions, tr)
		}
	})
	proc := processor.NewProcessor(processor.Config{Store: m.store, Now: func() time.Time { return m.clock },
		OnSnapshotReceived: m.OnSnapshot})
	for i := 1; i <= rounds; i++ {
		m.clock = start.Add(time.Duration(i) * 10 * time.Second)
		r := read(i)
		row := apm.APMService{Namespace: "shop", Name: "checkout", SpanCount: r.spans, ErrorCount: r.errors,
			SuccessRate: 1 - float64(r.errors)/float64(r.spans), P99Ms: 120, RPS: float64(r.spans) / 900, LatestSpanUnixNano: r.latest}
		s := crashScenario{}.snapshot(start, m.clock, false)
		var svc cluster.Service
		svc.Summary.Namespace, svc.Summary.Name = "shop", "checkout"
		s.Services = []cluster.Service{svc}
		s.OTel = &cluster.OTelSnapshot{APMServices: []apm.APMService{row}}
		if runtime != nil {
			if rt := runtime(i); rt != nil {
				s.OTel.RuntimeNow = []apm.ServiceRuntimeNow{*rt}
			}
		}
		s.AgentRunID, s.SnapshotSeq = "run-a", uint64(i)
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var wire cluster.ClusterSnapshot
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if err := proc.ProcessSnapshot(context.Background(), mergeCluster, &wire); err != nil {
			t.Fatal(err)
		}
		proc.WaitIdle()
	}
	return changes, transitions
}

// perMinute 第 i 轮在第几分钟（第 1–6 轮是第 0 分钟）；每分钟第一轮有新请求
func perMinute(i int) (minute int64, first bool) { return int64((i - 1) / 6), (i-1)%6 == 0 }

// 低流量的几组读数（窗口 15 分钟；请求数一直不到 30）
var lowTrafficCases = map[string]func(i int) windowReading{
	// 开头一批 5 个失败，之后每分钟一个成功：窗口里的失败一直是开头那 5 个
	"一批失败后只有成功": func(i int) windowReading {
		minute, _ := perMinute(i)
		return windowReading{spans: 5 + minute, errors: 5, latest: 1_000 + minute}
	},
	// 每分钟一个请求，全部失败
	"每分钟一个失败": func(i int) windowReading {
		minute, _ := perMinute(i)
		return windowReading{spans: 1 + minute, errors: 1 + minute, latest: 1_000 + minute}
	},
}

// failsAgainAt 开头一批 5 个失败，之后每分钟一个成功，第 minute 分钟起窗口里多一个新的失败
func failsAgainAt(minute int64) func(i int) windowReading {
	return func(i int) windowReading {
		m, _ := perMinute(i)
		errors := int64(5)
		if m >= minute {
			errors = 6
		}
		return windowReading{spans: 5 + m, errors: errors, latest: 1_000 + m}
	}
}

// 低流量服务开头一批失败、之后只有成功：开立照旧，升级没有开立之后的新依据，不升级（改之前第 8 分 10 秒升级）
func TestLowTraffic_StaleFailuresDoNotEscalate(t *testing.T) {
	changes := runWindow(t, 90, lowTrafficCases["一批失败后只有成功"], nil)
	if !slices.Equal(changes, []string{"created@2m10s"}) {
		t.Errorf("应只开立、不升级：%v", changes)
	}
}

// 开立之后又有新的失败：照常升级。保持期早已满足的，等到新的失败那一轮升级
func TestLowTraffic_NewFailureAfterOpenEscalates(t *testing.T) {
	for name, tc := range map[string]struct {
		read func(i int) windowReading
		want []string
	}{
		"每分钟一个失败（第 2 分钟凑满三个才起算）": {lowTrafficCases["每分钟一个失败"], []string{"created@4m10s", "escalated@10m10s"}},
		"第 6 分钟又失败一次（与改之前同一时刻）":  {failsAgainAt(6), []string{"created@2m10s", "escalated@8m10s"}},
		"第 10 分钟才又失败一次":          {failsAgainAt(10), []string{"created@2m10s", "escalated@10m10s"}},
	} {
		t.Run(name, func(t *testing.T) {
			if changes := runWindow(t, 90, tc.read, nil); !slices.Equal(changes, tc.want) {
				t.Errorf("变化 %v，应为 %v", changes, tc.want)
			}
		})
	}
}

// 同一个服务同时有别的信号（连接池占满，自己到了警告的程度）：是独立的印证，按合起来的风险照常升级（与改之前同一时刻），不被压掉
func TestLowTraffic_OtherSignalStillEscalates(t *testing.T) {
	one, ten := 1.0, 10.0
	saturated := func(int) *apm.ServiceRuntimeNow {
		return &apm.ServiceRuntimeNow{Service: "checkout", Namespace: "shop",
			Pools: []apm.RuntimePoolNow{{Name: "db", Used: &ten, Max: &ten, Pending: &one}}}
	}
	changes := runWindow(t, 90, lowTrafficCases["一批失败后只有成功"], saturated)
	if want := []string{"created@2m10s", "severity_raised@5m10s", "escalated@8m10s"}; !slices.Equal(changes, want) {
		t.Errorf("同时有别的信号应照常升级：%v，应为 %v", changes, want)
	}
}

// 阳性对照：高流量（窗口请求 ≥ 30）的开立、升级时刻与改之前一样
func TestLowTraffic_HighTrafficUnchanged(t *testing.T) {
	want := []string{"created@2m10s", "severity_raised@2m50s", "escalated@7m20s"}
	for name, read := range map[string]func(i int) windowReading{
		"一直失败":      func(i int) windowReading { return windowReading{1000, 1000, int64(1_000 + i)} },
		"一批失败后只有成功": func(i int) windowReading { return windowReading{1000 + int64(i)*10, 400, int64(1_000 + i)} },
	} {
		t.Run(name, func(t *testing.T) {
			if changes := runWindow(t, 90, read, nil); !slices.Equal(changes, want) {
				t.Errorf("变化 %v，应与改之前一样 %v", changes, want)
			}
		})
	}
}

// 开立时只有一个弱信号（低流量服务的失败，别的信号一点都没有）：建事件那一次标 WeakOpening；之后的升级不标。
// 对照：同时有别的信号（连接池占满）的、高流量的（不是弱信号）开立不标
func TestLowTraffic_WeakOpeningMarked(t *testing.T) {
	weakOf := func(transitions []aiops.IncidentTransition) map[aiops.TransitionKind]bool {
		out := map[aiops.TransitionKind]bool{}
		for _, tr := range transitions {
			out[tr.Kind] = out[tr.Kind] || tr.WeakOpening
		}
		return out
	}
	_, weak := runWindowTransitions(t, 90, lowTrafficCases["每分钟一个失败"], nil)
	if got := weakOf(weak); !got[aiops.TransitionCreated] || got[aiops.TransitionEscalated] {
		t.Errorf("只有一个弱信号：开立标、升级不标：%v", got)
	}
	one, ten := 1.0, 10.0
	saturated := func(int) *apm.ServiceRuntimeNow {
		return &apm.ServiceRuntimeNow{Service: "checkout", Namespace: "shop",
			Pools: []apm.RuntimePoolNow{{Name: "db", Used: &ten, Max: &ten, Pending: &one}}}
	}
	_, two := runWindowTransitions(t, 90, lowTrafficCases["一批失败后只有成功"], saturated)
	if len(two) == 0 || two[0].Kind != aiops.TransitionCreated || two[0].WeakOpening {
		t.Errorf("同时有别的信号：开立不标：%+v", two)
	}
	_, hard := runWindowTransitions(t, 90, func(i int) windowReading { return windowReading{1000, 1000, int64(1_000 + i)} }, nil)
	if len(hard) == 0 || hard[0].Kind != aiops.TransitionCreated || hard[0].WeakOpening {
		t.Errorf("高流量的失败不是弱信号：开立不标：%+v", hard)
	}
}
