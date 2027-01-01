package core

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// tracedRequest 一个请求：从开始算的时刻与耗时
type tracedRequest struct {
	at time.Duration
	ms float64
}

// slowLineMs 这里的请求多慢算慢（与主控判 P99 过线的界线相同，另写一份作对照）
const slowLineMs = 5000

// windowStats 时刻 now 往前 15 分钟窗口里这些请求的统计，与 Agent 的服务汇总同一口径
// （P99 按位置线性插值；没有慢请求时最近一次慢请求的时间为 0）
func windowStats(start time.Time, requests []tracedRequest, now time.Duration) (apm.APMService, bool) {
	row := apm.APMService{Namespace: "shop", Name: "checkout", SuccessRate: 1}
	var durations []float64
	for _, r := range requests {
		if r.at > now || r.at <= now-apm.SnapshotWindow {
			continue
		}
		durations = append(durations, r.ms)
		at := start.Add(r.at).UnixNano()
		row.LatestSpanUnixNano = max(row.LatestSpanUnixNano, at)
		if r.ms > slowLineMs {
			row.LatestSlowUnixNano = max(row.LatestSlowUnixNano, at)
		}
	}
	if len(durations) == 0 {
		return row, false
	}
	slices.Sort(durations)
	pos := 0.99 * float64(len(durations)-1)
	low := int(math.Floor(pos))
	high := min(low+1, len(durations)-1)
	row.SpanCount = int64(len(durations))
	row.P99Ms = durations[low] + (durations[high]-durations[low])*(pos-float64(low))
	row.RPS = float64(len(durations)) / apm.SnapshotWindow.Seconds()
	return row, true
}

// requestsEvery 从 from 到 to 每隔 step 一个请求，耗时按时刻给
func requestsEvery(from, to, step time.Duration, ms func(at time.Duration) float64) []tracedRequest {
	var out []tracedRequest
	for at := from; at <= to; at += step {
		out = append(out, tracedRequest{at, ms(at)})
	}
	return out
}

// runRequests 经真实的 Processor、引擎与状态机跑 rounds 轮（10 秒一轮），每轮的服务统计按窗口里的请求现算；
// oldAgent 为真时不带「最近一次慢请求的时间」。返回这个服务上的事件变化（kind@从开始算的时刻）
func runRequests(t *testing.T, rounds int, requests []tracedRequest, oldAgent bool) []string {
	t.Helper()
	m := newMergeEngine(t)
	start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	m.clock = start
	m.scorer.SetClock(func() time.Time { return m.clock })
	m.engine.now = func() time.Time { return m.clock }
	changes := []string{}
	m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		if tr.SubjectKey == readingService {
			changes = append(changes, string(tr.Kind)+"@"+m.clock.Sub(start).String())
		}
	})
	proc := processor.NewProcessor(processor.Config{Store: m.store, Now: func() time.Time { return m.clock },
		OnSnapshotReceived: m.OnSnapshot})
	for i := 1; i <= rounds; i++ {
		elapsed := time.Duration(i) * 10 * time.Second
		m.clock = start.Add(elapsed)
		s := crashScenario{}.snapshot(start, m.clock, false)
		var svc cluster.Service
		svc.Summary.Namespace, svc.Summary.Name = "shop", "checkout"
		s.Services = []cluster.Service{svc}
		s.OTel = &cluster.OTelSnapshot{APMServices: []apm.APMService{}}
		if row, ok := windowStats(start, requests, elapsed); ok {
			if oldAgent {
				row.LatestSlowUnixNano = 0
			}
			s.OTel.APMServices = append(s.OTel.APMServices, row)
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
	return changes
}

// slowIf 满足条件的时刻耗时 slowMs，其余 100 毫秒
func slowIf(slowMs float64, slow func(at time.Duration) bool) func(time.Duration) float64 {
	return func(at time.Duration) float64 {
		if slow(at) {
			return slowMs
		}
		return 100
	}
}

// 请求少的服务慢过一次、之后都快：窗口的 P99 在那个请求移出之前一直超线，但没有新的慢请求 ⇒ 不开立、不升档、不升级
func TestSlowEvidence_OneSlowRequestIsNotOngoing(t *testing.T) {
	const at = 30 * time.Minute
	once := func(t time.Duration) bool { return t == at }
	for name, requests := range map[string][]tracedRequest{
		"每分钟一个请求，慢 8 秒":     requestsEvery(0, time.Hour, time.Minute, slowIf(8_000, once)),
		"每分钟一个请求，慢 30 秒":    requestsEvery(0, time.Hour, time.Minute, slowIf(30_000, once)),
		"每 15 秒一个请求，慢 30 秒": requestsEvery(0, time.Hour, 15*time.Second, slowIf(30_000, once)),
		"每 10 秒一个请求，慢 60 秒": requestsEvery(0, time.Hour, 10*time.Second, slowIf(60_000, once)),
	} {
		t.Run(name, func(t *testing.T) {
			if changes := runRequests(t, 360, requests, false); len(changes) != 0 {
				t.Errorf("只慢过一次不应开事件：%v", changes)
			}
		})
	}
}

// 开立之后就不再慢的：停在警告，不升档、不升级；最后一个慢请求（第 33 分钟）满 15 分钟移出窗口，再稳 5 分钟照常恢复
func TestSlowEvidence_NoNewSlowRequestDoesNotEscalate(t *testing.T) {
	requests := requestsEvery(0, time.Hour, time.Minute, slowIf(8_000, func(at time.Duration) bool {
		return at >= 30*time.Minute && at <= 33*time.Minute
	}))
	want := []string{"created@32m0s", "recovery_started@53m0s"}
	if changes := runRequests(t, 360, requests, false); !slices.Equal(changes, want) {
		t.Errorf("变化 %v，应为 %v", changes, want)
	}
}

// 又来了新的慢请求：到那一轮照常开立
func TestSlowEvidence_NewSlowRequestCounts(t *testing.T) {
	requests := requestsEvery(0, time.Hour, time.Minute, slowIf(8_000, func(at time.Duration) bool {
		return at == 30*time.Minute || at == 36*time.Minute
	}))
	changes := runRequests(t, 360, requests, false)
	if len(changes) == 0 || changes[0] != "created@36m0s" {
		t.Errorf("第 36 分钟又慢了一次，应在那一轮开立：%v", changes)
	}
}

// 一直在慢的与请求多的：开立、升档、升级的时刻与不看慢请求时间（旧版 Agent 不带）时一轮不差
func TestSlowEvidence_OngoingAndBusyUnchanged(t *testing.T) {
	since := func(from time.Duration) func(time.Duration) bool {
		return func(at time.Duration) bool { return at >= from }
	}
	for name, requests := range map[string][]tracedRequest{
		"每分钟一个，一开始就全慢":        requestsEvery(10*time.Second, time.Hour, time.Minute, slowIf(8_000, since(0))),
		"每 3 分钟一个，全慢":         requestsEvery(10*time.Second, time.Hour, 3*time.Minute, slowIf(8_000, since(0))),
		"每 15 秒一个，第 30 分钟起全慢": requestsEvery(0, time.Hour, 15*time.Second, slowIf(8_000, since(30*time.Minute))),
		"每 5 秒一个，第 30 分钟起全慢":  requestsEvery(0, time.Hour, 5*time.Second, slowIf(8_000, since(30*time.Minute))),
		"每 5 秒一个，每两分钟慢一个": requestsEvery(0, time.Hour, 5*time.Second, slowIf(8_000, func(at time.Duration) bool {
			return at >= 30*time.Minute && at%(2*time.Minute) == 0
		})),
		"每 5 秒一个，只慢过一阵": requestsEvery(0, time.Hour, 5*time.Second, slowIf(8_000, func(at time.Duration) bool {
			return at >= 30*time.Minute && at < 31*time.Minute
		})),
	} {
		t.Run(name, func(t *testing.T) {
			before, after := runRequests(t, 360, requests, true), runRequests(t, 360, requests, false)
			if !slices.Equal(before, after) || !hasChange(after, aiops.TransitionEscalated) {
				t.Errorf("变化 %v，应与不看慢请求时间时一样 %v，且升级过", after, before)
			}
		})
	}
}

// 旧版 Agent 不带最近一次慢请求的时间：与原来一样，新来的请求就算新读数
func TestSlowEvidence_OldAgentUnchanged(t *testing.T) {
	requests := requestsEvery(10*time.Second, time.Hour, time.Minute, slowIf(8_000, func(at time.Duration) bool { return at == 10*time.Second }))
	want := []string{"created@2m10s", "severity_raised@6m10s", "escalated@11m10s", "recovery_started@26m50s"}
	if changes := runRequests(t, 180, requests, true); !slices.Equal(changes, want) {
		t.Errorf("变化 %v，应为 %v", changes, want)
	}
}
