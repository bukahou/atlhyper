package memoryfill

import (
	"fmt"
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

const (
	testLimit = 1 << 30
	testStep  = 2 * time.Minute
)

// testStart 周一上午八点；容器都是这时候起来的
var testStart = time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)

// shape 起来 up 之后的内存（占上限的比例），at 是那一刻；ok = false 这一份没有
type shape func(up time.Duration, at time.Time) (ratio float64, ok bool)

func always(f func(up time.Duration, at time.Time) float64) shape {
	return func(up time.Duration, at time.Time) (float64, bool) { return f(up, at), true }
}

// noisy 每一份各自抖动 by
func noisy(rng *rand.Rand, by float64, s shape) shape {
	return func(up time.Duration, at time.Time) (float64, bool) {
		v, ok := s(up, at)
		return v + by*rng.NormFloat64(), ok
	}
}

func testPod(name string, ratio, limit float64) cluster.Pod {
	return cluster.Pod{
		Summary: cluster.PodSummary{Namespace: "shop", Name: name, OwnerKind: "StatefulSet", OwnerName: "db", CreatedAt: testStart},
		Status:  cluster.PodStatus{Phase: "Running", MemoryUsage: fmt.Sprint(int64(ratio * testLimit))},
		Containers: []cluster.PodContainerDetail{{Name: "db", State: "running",
			Limits: map[string]string{"memory": fmt.Sprint(int64(limit * testLimit))}}},
	}
}

var testOwners = map[string]string{"shop/pod/db-0": "shop/statefulset/db", "shop/pod/db-1": "shop/statefulset/db"}

// firstSaid 放 lasts 这么久，第一次说是起来多久之后；没说过为 -1
func firstSaid(s shape, lasts time.Duration) (time.Duration, aiops.MemoryFilling) {
	t := NewTracker()
	for up := time.Duration(0); up < lasts; up += testStep {
		ratio, ok := s(up, testStart.Add(up))
		if !ok {
			continue
		}
		snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{testPod("db-0", min(max(ratio, 0.01), 1), 1)}}
		if found := t.Observe("c1", snap, testOwners, testStart.Add(up)); len(found) > 0 {
			return up, found[0].Memory
		}
	}
	return -1, aiops.MemoryFilling{}
}

func hoursOf(d time.Duration) float64 { return d.Hours() }

// 会停的、会落回来的、离上限还远的，换着样子各放几份，一次都不该说
func TestJudge_NotLeaking(t *testing.T) {
	t.Parallel()
	saw := func(every, low, high float64) shape { // 每 every 小时回收一次
		return always(func(up time.Duration, _ time.Time) float64 {
			return low + (high-low)*math.Mod(hoursOf(up), every)/every
		})
	}
	daily := func(low, high, sharp float64) shape { // 早上八点最低，晚上八点最高；sharp 越大越像梯形
		return always(func(up time.Duration, _ time.Time) float64 {
			return (low+high)/2 - (high-low)/2*math.Tanh(sharp*math.Cos(2*math.Pi*hoursOf(up)/24))/math.Tanh(sharp)
		})
	}
	warm := func(from, to, tau float64) shape {
		return always(func(up time.Duration, _ time.Time) float64 { return to - (to-from)*math.Exp(-hoursOf(up)/tau) })
	}
	cases := map[string]shape{
		"平着":            always(func(time.Duration, time.Time) float64 { return 0.6 }),
		"平着，离上限很近":      always(func(time.Duration, time.Time) float64 { return 0.93 }),
		"起来后一小时里涨到八成":   warm(0.2, 0.8, 0.4),
		"起来后三小时里涨到八成多":  warm(0.2, 0.86, 1.2),
		"起来后半天里慢慢涨到八成":  warm(0.2, 0.8, 4),
		"起来后一天里慢慢涨到八成":  warm(0.3, 0.82, 9),
		"起来后两小时匀速涨到九成":  always(func(up time.Duration, _ time.Time) float64 { return min(0.2+0.35*hoursOf(up), 0.9) }),
		"回收：半小时一次":      saw(0.5, 0.4, 0.8),
		"回收：两小时一次":      saw(2, 0.3, 0.92),
		"回收：五小时一次":      saw(5, 0.3, 0.84),
		"回收：十一小时一次":     saw(11, 0.35, 0.84),
		"每天起落":          daily(0.35, 0.85, 0.1),
		"每天起落，早上涨得快":    daily(0.3, 0.84, 2),
		"每天起落，高的时候离上限近": daily(0.6, 0.88, 0.1),
		"一次跳上去": always(func(up time.Duration, _ time.Time) float64 {
			return map[bool]float64{true: 0.3, false: 0.88}[hoursOf(up) < 9]
		}),
		"跳了三次": always(func(up time.Duration, _ time.Time) float64 { return min(0.3+0.2*math.Floor(hoursOf(up)/7), 0.9) }),
		"每晚两小时的批处理": always(func(up time.Duration, _ time.Time) float64 {
			if in := math.Mod(hoursOf(up), 24) - 14; in > 0 && in < 2 {
				return 0.3 + 0.3*in
			}
			return 0.3
		}),
		"涨得很慢": always(func(up time.Duration, _ time.Time) float64 { return 0.3 + 0.004*hoursOf(up) }),
		"七成上下徘徊": always(func(up time.Duration, _ time.Time) float64 {
			return 0.75 + 0.06*math.Sin(hoursOf(up)/3) + 0.04*math.Sin(hoursOf(up)/1.3)
		}),
		"断了三小时，回来高了一截": func(up time.Duration, _ time.Time) (float64, bool) {
			return map[bool]float64{true: 0.55, false: 0.87}[hoursOf(up) < 6], hoursOf(up) < 5 || hoursOf(up) > 8
		},
		"每小时断十分钟的平着": func(up time.Duration, _ time.Time) (float64, bool) { return 0.8, up%time.Hour < 50*time.Minute },
	}
	for name, s := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for seed := range uint64(4) {
				rng := rand.New(rand.NewPCG(seed, 3))
				if at, m := firstSaid(noisy(rng, []float64{0, 0.004, 0.01, 0.02}[seed], s), 5*24*time.Hour); at >= 0 {
					t.Errorf("第 %d 份：起来 %v 之后说了：%s", seed, at, m.Words())
				}
			}
		})
	}
}

// 真的在漏的：到上限之前说得出来，估的时刻包得住真的到的时刻（夜里会停一阵的，最多差出三小时）
func TestJudge_Leaking(t *testing.T) {
	t.Parallel()
	line := func(from, hours float64) shape {
		return always(func(up time.Duration, _ time.Time) float64 { return from + (1-from)*hoursOf(up)/hours })
	}
	cases := map[string]struct {
		shape shape
		full  float64 // 起来几小时到上限
		ahead float64 // 至少提前几小时
	}{
		"五小时到上限":          {line(0.2, 5), 5, 0.25},
		"六小时到上限":          {line(0.2, 6), 6, 0.6},
		"十二小时到上限":         {line(0.3, 12), 12, 1.5},
		"一天到上限":           {line(0.3, 24), 24, 3},
		"两天到上限":           {line(0.2, 48), 48, 12},
		"四天到上限":           {line(0.2, 96), 96, 5},
		"平了十小时之后开始漏，七小时到": {always(func(up time.Duration, _ time.Time) float64 { return 0.4 + 0.6*max(hoursOf(up)-10, 0)/7 }), 17, 0.6},
		"带着一小时一次的回收在漏": {always(func(up time.Duration, _ time.Time) float64 {
			return 0.2 + 0.7*hoursOf(up)/10 + 0.1*math.Mod(hoursOf(up), 1)
		}), 10, 1},
		"白天漏、夜里不漏": {always(func(up time.Duration, _ time.Time) float64 { // 每天只在前十二小时漏，每小时 2.2%
			days := math.Floor(hoursOf(up) / 24)
			return 0.2 + 0.022*(12*days+min(math.Mod(hoursOf(up), 24), 12))
		}), 72.4, 6},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for seed := range uint64(4) {
				rng := rand.New(rand.NewPCG(seed, 5))
				at, m := firstSaid(noisy(rng, []float64{0, 0.004, 0.008, 0.012}[seed], c.shape), time.Duration(c.full*float64(time.Hour)))
				if at < 0 {
					t.Errorf("第 %d 份：到了上限还没说", seed)
					continue
				}
				full := testStart.Add(time.Duration(c.full * float64(time.Hour)))
				if ahead := c.full - at.Hours(); ahead < c.ahead {
					t.Errorf("第 %d 份：只提前了 %.1f 小时", seed, ahead)
				}
				if full.Before(m.FullFrom.Add(-time.Hour)) || full.After(m.FullTo.Add(3*time.Hour)) {
					t.Errorf("第 %d 份：估的 %s 到 %s，真的是 %s", seed, m.FullFrom.Format("02 15:04"), m.FullTo.Format("02 15:04"), full.Format("02 15:04"))
				}
				if seed == 1 {
					t.Logf("提前 %.1f 小时；%s", c.full-at.Hours(), m.Words())
				}
			}
		})
	}
}
