package query

import (
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/machine"
	"AtlHyper/model_v3/metrics"
)

// 定时器触发的那一次怎样了
func TestTimerResult(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	for name, tc := range map[string]struct {
		service, kind string
		after         time.Duration
		want          machine.RunResult
	}{
		"跑完了":          {"inactive", "oneshot", time.Minute, machine.RunOK},
		"跑完了，不写种类":     {"inactive", "simple", time.Minute, machine.RunOK},
		"跑完之后留着":       {"active", "oneshot", time.Minute, machine.RunOK},
		"还在跑":          {"activating", "oneshot", time.Minute, machine.RunRunning},
		"还在跑，simple 的": {"active", "simple", time.Minute, machine.RunRunning},
		"失败了":          {"failed", "oneshot", time.Minute, machine.RunFailed},
		"刚触发，状态可能还是上一次": {"failed", "oneshot", 200 * time.Millisecond, machine.RunRunning},
		"触发的是别的单元":      {"", "", time.Minute, machine.RunUnknown},
	} {
		if got := timerResult(tc.service, tc.kind, start, start.Add(tc.after)); got != tc.want {
			t.Errorf("%s：%s，要 %s", name, got, tc.want)
		}
	}
}

func TestMomentOf(t *testing.T) {
	for seconds, want := range map[float64]string{1_800_000_000.25: "2027-01-15T08:00:00.25Z", 0: "", -5: "", 1e300: ""} {
		got, ok := momentOf(seconds)
		if ok != (want != "") || ok && got.Format(time.RFC3339Nano) != want {
			t.Errorf("%v：%v %v，要 %q", seconds, got, ok, want)
		}
	}
	zero := 0.0
	if _, ok := momentOf(zero / zero); ok {
		t.Error("不是数的也算成了时刻")
	}
}

// 往回查到的与最近的合在一起：同一次只有一条，用知道结果的那条
func TestMergeRuns(t *testing.T) {
	at := func(minutes int) time.Time {
		return time.Unix(1_800_000_000, 0).Add(time.Duration(minutes) * time.Minute)
	}
	older := []machine.ScriptRun{{Start: at(0), Result: machine.RunUnknown}, {Start: at(10), Result: machine.RunUnknown}}
	recent := []machine.ScriptRun{{Start: at(10), Result: machine.RunFailed}, {Start: at(20), Result: machine.RunRunning}}
	got := mergeRuns(older, recent)
	want := []machine.ScriptRun{older[0], recent[0], recent[1]}
	if !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
}

// 机器送来再多也只看这么多个，别的机器的不受影响
func TestFirstPerMachine(t *testing.T) {
	var list []machine.Script
	for range scriptsPerMachine + 50 {
		list = append(list, machine.Script{Machine: "a"})
	}
	got := firstPerMachine(append(list, machine.Script{Machine: "b"}))
	if len(got) != scriptsPerMachine+1 || got[len(got)-1].Machine != "b" {
		t.Errorf("留下 %d 个", len(got))
	}
}

// 两条查询都先按服务名与指标名筛（表按它们排），不扫别的
func TestScriptQueries_NarrowFirst(t *testing.T) {
	for _, q := range []string{timerRunsQuery(time.Hour, true), timerRunsQuery(time.Hour, false), cronRunsQuery(time.Hour)} {
		if !strings.Contains(q, "WHERE ServiceName = 'machine' AND MetricName IN ('") || strings.Contains(q, "%!") {
			t.Errorf("%s", q)
		}
	}
	if strings.Contains(strings.Split(timerRunsQuery(time.Hour, false), "WHERE ServiceName")[1], metrics.MetricUnitState) {
		t.Error("往回多查的那一段把每个单元的状态也读了")
	}
}
