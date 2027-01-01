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

const readingService = "shop/service/checkout"

// readingCase 一个服务 15 分钟（90 轮、10 秒一份快照）里每轮读到的统计：
// spans / errors 为窗口里的请求数与失败数，p99 为窗口 P99，latest(i) 为第 i 轮（从 1 起）读到的最新 span 时间（0 = 旧版 Agent 不带）
type readingCase struct {
	spans, errors int64
	p99           float64
	latest        func(i int) int64
	// runtime 第 i 轮这个服务运行时的最新值（nil = 不带运行时）
	runtime func(i int) *apm.ServiceRuntimeNow
}

// readingRun 一组跑完记下的：每轮基线有没有学进请求量（新读数轮数）、「当前异常」里有没有这个服务的确定性异常（显示），以及事件变化
type readingRun struct {
	learned   int64
	displayed int
	changes   []string
	state     aiops.EntityState
}

// runReadings 经真实的 Processor 与引擎跑一组：快照按 JSON 往返（与 Agent 上报一样），服务实体同时有 K8s Service
func runReadings(t *testing.T, rc readingCase) readingRun {
	t.Helper()
	m := newMergeEngine(t)
	start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	m.clock = start
	m.scorer.SetClock(func() time.Time { return m.clock })
	m.engine.now = func() time.Time { return m.clock }
	var run readingRun
	m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		if tr.SubjectKey == readingService {
			run.changes = append(run.changes, string(tr.Kind)+"@"+m.clock.Sub(start).String())
		}
	})
	proc := processor.NewProcessor(processor.Config{Store: m.store, Now: func() time.Time { return m.clock },
		OnSnapshotReceived: m.OnSnapshot})
	for i := 1; i <= 90; i++ {
		m.clock = start.Add(time.Duration(i) * 10 * time.Second)
		successRate := 1 - float64(rc.errors)/float64(rc.spans)
		row := apm.APMService{Namespace: "shop", Name: "checkout", SpanCount: rc.spans, ErrorCount: rc.errors,
			SuccessRate: successRate, P99Ms: rc.p99, RPS: float64(rc.spans) / 900, LatestSpanUnixNano: rc.latest(i)}
		s := crashScenario{}.snapshot(start, m.clock, false)
		var svc cluster.Service
		svc.Summary.Namespace, svc.Summary.Name = "shop", "checkout"
		s.Services = []cluster.Service{svc}
		s.OTel = &cluster.OTelSnapshot{APMServices: []apm.APMService{row}}
		if rc.runtime != nil {
			if rt := rc.runtime(i); rt != nil {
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
		for _, a := range m.anomalyCache[mergeCluster] {
			if a.EntityKey == readingService && a.IsAnomaly && (a.MetricName == "apm_high_error_rate" || a.MetricName == "apm_high_p99_latency") {
				run.displayed++
				break
			}
		}
	}
	run.learned = m.baselineCount(readingService, "apm_rps")
	if e := m.sm.GetEntry(mergeCluster, readingService); e != nil {
		run.state = e.CurrentState
	}
	return run
}

func fixedLatest(int) int64       { return 1_000 }
func advancingLatest(i int) int64 { return int64(1_000 + i) }

func hasChange(changes []string, kind aiops.TransitionKind) bool {
	return slices.ContainsFunc(changes, func(c string) bool { return len(c) > len(kind) && c[:len(kind)+1] == string(kind)+"@" })
}

// 同一批请求（最新 span 时间一直没变）在 15 分钟窗口里每轮都被读到：只当一次新读数，不开事件；
// 「当前异常」照样每轮显示（沿用的读数照常给页面看）
func TestAPMReadings_SameBatchCountedOnce(t *testing.T) {
	cases := map[string]readingCase{
		"三个失败请求":  {spans: 3, errors: 3, latest: fixedLatest},
		"一千个失败请求": {spans: 1000, errors: 1000, latest: fixedLatest},
		"一个慢请求":   {spans: 1, p99: 8000, latest: fixedLatest},
	}
	for name, rc := range cases {
		t.Run(name, func(t *testing.T) {
			run := runReadings(t, rc)
			t.Logf("新读数 %d 轮、显示 %d 轮、变化 %v", run.learned, run.displayed, run.changes)
			if run.learned != 1 {
				t.Errorf("同一批请求学进基线 %d 次，应只 1 次", run.learned)
			}
			if len(run.changes) != 0 {
				t.Errorf("同一批请求不应开事件：%v", run.changes)
			}
			if run.displayed != 90 {
				t.Errorf("「当前异常」显示 %d 轮，沿用的读数应每轮照常显示（90）", run.displayed)
			}
		})
	}
}

// 反向对照：最新 span 时间每轮都往前走（一直有新请求）时每轮都是新读数，照常开立、升级；
// 每 3 轮走一次时只有那几轮是新读数，同样开立、升级
func TestAPMReadings_NewRequestsCountedEachTime(t *testing.T) {
	for name, tc := range map[string]struct {
		latest func(int) int64
		want   int64
	}{
		"每轮都有新请求":   {advancingLatest, 90},
		"每三轮有一次新请求": {func(i int) int64 { return int64(1_000 + (i-1)/3) }, 30},
	} {
		t.Run(name, func(t *testing.T) {
			run := runReadings(t, readingCase{spans: 1000, errors: 1000, latest: tc.latest})
			t.Logf("新读数 %d 轮、变化 %v", run.learned, run.changes)
			if run.learned != tc.want {
				t.Errorf("新读数 %d 轮，应为 %d", run.learned, tc.want)
			}
			if !hasChange(run.changes, aiops.TransitionCreated) || !hasChange(run.changes, aiops.TransitionEscalated) {
				t.Errorf("一直有新的失败请求，应开立并升级：%v", run.changes)
			}
		})
	}
}

// 正常采到 20 轮失败请求、开了警告之后，读数不再更新（服务列表查询一直失败，Agent 送的是上一份）：
// 不当成恢复、不继续升级、不按服务已删除处理，一直停在警告。
// 前 20 轮里错误率的 5% 硬线在冷启动期过了防抖（从第一个点起 60 秒）也报，严重度在这 20 轮里升一档
func TestAPMReadings_StalledReadingKeepsWarning(t *testing.T) {
	run := runReadings(t, readingCase{spans: 1000, errors: 1000, latest: func(i int) int64 {
		return int64(1_000 + min(i, 20))
	}})
	t.Logf("新读数 %d 轮、变化 %v、最后状态 %s", run.learned, run.changes, run.state)
	if run.learned != 20 {
		t.Errorf("新读数 %d 轮，应为前 20 轮", run.learned)
	}
	if !slices.Equal(run.changes, []string{"created@2m10s", "severity_raised@2m50s"}) {
		t.Errorf("应只在前 20 轮里开立并升档，之后不恢复、不升级：%v", run.changes)
	}
	if run.state != aiops.StateWarning {
		t.Errorf("最后状态 %s，应停在警告", run.state)
	}
}

// 阳性对照：旧版 Agent 不带最新 span 时间，与现在一样每轮都当新读数，同一批失败请求照样开立、升级
func TestAPMReadings_LegacyAgentUnchanged(t *testing.T) {
	run := runReadings(t, readingCase{spans: 1000, errors: 1000, latest: func(int) int64 { return 0 }})
	t.Logf("新读数 %d 轮、变化 %v", run.learned, run.changes)
	if run.learned != 90 {
		t.Errorf("旧版 Agent 新读数 %d 轮，应与现在一样每轮都算（90）", run.learned)
	}
	if !hasChange(run.changes, aiops.TransitionCreated) || !hasChange(run.changes, aiops.TransitionEscalated) {
		t.Errorf("旧版 Agent 应与现在一样开立并升级：%v", run.changes)
	}
}
