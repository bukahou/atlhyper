package sustained

import (
	"math"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

// 应用只送一部分链路、链路里写着比例的

func fewer(found []simFinding) (out []simFinding) {
	for _, f := range found {
		if f.Kind == KindRequests {
			out = append(out, f)
		}
	}
	return out
}

func changesAt(at time.Time, before, after float64) func(time.Time) float64 {
	return func(t time.Time) float64 {
		if t.Before(at) {
			return before
		}
		return after
	}
}

// 送来的从全部改成一成，请求没少：不能报「请求少了」。没写比例的看不出来，照旧会报（对照：这个装置报得出来）
func TestSampled_ChangingTheRatioIsNotFewerRequests(t *testing.T) {
	at := simEpoch.Add(simStart + 40*time.Minute)
	s := shape{name: "改成只送一成", rate: steady(20), ms: lognormal(40, 0.5), kept: changesAt(at, 1, 0.1)}
	for seed := range uint64(3) {
		if found := fewer(play(t, s, seed, 3*time.Hour)); len(found) != 0 {
			t.Errorf("第 %d 次：请求没少却报了 %+v", seed, found[0].Usual)
		}
	}
	s.mute = true
	if found := fewer(play(t, s, 1, 3*time.Hour)); len(found) == 0 {
		t.Error("没写比例的应当照旧报：这个装置报不出来")
	}
}

// 一直只送一成的服务，请求真的少了照样报，说的是真的每分钟几个
func TestSampled_FewerRequestsInRealNumbers(t *testing.T) {
	at := simEpoch.Add(simStart + 40*time.Minute)
	s := shape{name: "只送一成", rate: changesAt(at, 20, 3), ms: lognormal(40, 0.5), kept: steady(0.1)}
	found := fewer(play(t, s, 1, 3*time.Hour))
	if len(found) == 0 {
		t.Fatal("请求掉到一成半，没有报")
	}
	u := found[0].Usual
	if u.SameTime == nil || math.Abs(*u.SameTime-1200) > 250 || u.Now == nil || *u.Now > 600 {
		t.Errorf("平时每分钟 1200 个、现在 180 个，说成了平时 %v、现在 %v", *u.SameTime, *u.Now)
	}
}

// 说不说得出好坏：估计一共够 50 个、真正收到的也够 30 个
func TestReading_TooFew(t *testing.T) {
	for _, c := range []struct {
		n, weight float64
		want      bool
	}{
		{49, 0, true}, {50, 0, false}, // 没有采样：照旧
		{40, 10, false}, // 一共 400 个，收到 40 个
		{29, 10, true},  // 收到的太少，P95 就是最慢的那一两个
		{40, 1.2, true}, // 一共才 48 个
	} {
		if got := (reading{n: c.n, weight: c.weight}).tooFew(); got != c.want {
			t.Errorf("收到 %v 个、一个抵 %v 个：太少 = %v，应当是 %v", c.n, c.weight, got, c.want)
		}
	}
}

// 送来的比例刚变过的十几分钟里不判请求少没少，之后照判
func TestRing_Resampled(t *testing.T) {
	at := simEpoch
	var r ring
	push := func(d time.Duration, weight float64) {
		r.push(reading{at: at.Add(d), n: 100, weight: weight, latest: int64(d)})
	}
	push(0, 0)
	push(time.Minute, 1.01)
	if r.resampled() {
		t.Error("没有变过")
	}
	push(2*time.Minute, 5)
	if !r.resampled() {
		t.Error("一个抵 1 个变成抵 5 个，没有看出来")
	}
	push(23*time.Minute, 5)
	if r.resampled() {
		t.Error("变完已经过了 20 分钟")
	}
}

func TestHourTotal(t *testing.T) {
	u := &usual{sameTime: [][]*hourOf{{{stats: apm.RequestStats{Count: 3600, Estimated: 36000}}}}, earlier: []*hourOf{{stats: apm.RequestStats{Count: 7200}}}}
	if got := u.busiest(); got != 10 {
		t.Errorf("平时最忙每秒 %v 个，应当是 10", got)
	}
	if got, ok := u.before(); !ok || got != 2 {
		t.Errorf("没写比例的小时：每秒 %v 个，应当是 2", got)
	}
}
