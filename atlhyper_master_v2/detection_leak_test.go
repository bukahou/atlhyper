package atlhyper_master_v2

import (
	"math"
	"time"
)

// 容器内存一直涨：到上限之前就该告诉人。会停的、会落回来的、离上限还远的不该报

const sceneMemoryLimit = 512.0 // MiB，各容器的上限

// memoryOf 一个容器此刻的内存（MiB）；没在跑为 0（metrics-server 没有它的读数）
func (a *sceneApp) memoryOf(p *scenePod, face podFace, now time.Time) float64 {
	if face.state != "running" {
		return 0
	}
	since := p.created
	if !face.lastAt.IsZero() {
		since = face.lastAt
	}
	jitter := 4 * math.Sin(float64(now.Unix())/97+float64(len(p.name)+int(p.name[len(p.name)-1]))) // 平时的小起伏
	switch {
	case a.usage != nil:
		return a.usage(now)
	case a.memory != nil:
		return max(min(a.memory(p, now.Sub(since), now)*sceneMemoryLimit+jitter, sceneMemoryLimit*a.limitTimes(p)), 20)
	case a.heap != nil: // 堆平时 80 MiB 上下，别的占 40 MiB
		return min(40+80*a.heap(now)+jitter, sceneMemoryLimit)
	}
	return 150 + jitter
}

// leaks 从 at 起用 over 从 from 涨到上限；每个 Pod 重启之后从头涨。小锯齿是垃圾回收
func leaks(at time.Time, over time.Duration, from float64) func(*scenePod, time.Duration, time.Time) float64 {
	return func(_ *scenePod, up time.Duration, now time.Time) float64 {
		up = min(up, max(now.Sub(at), 0))
		gc := 0.03 * math.Mod(up.Minutes(), 7) / 7
		return from + (1-from)*up.Seconds()/over.Seconds() + gc
	}
}

// killedAtLimit 各副本涨到上限（full 是第一个到的时刻，之后隔 apart 一个）被系统终止一次，又起来
func killedAtLimit(p *detectionPlay, app string, full time.Time, apart time.Duration) {
	p.healed = full.Add(time.Minute)
	for i, pod := range p.w.app(app).pods {
		pod.life = diesOnce(full.Add(time.Duration(i)*apart), 25*time.Second, "OOMKilled", pod.life)
	}
}

// longRun 长的一段一分钟一份，最后十分钟按 10 秒一份
func (p *detectionPlay) longRun(d time.Duration) {
	p.coarse(d - 10*time.Minute)
	p.live(10 * time.Minute)
}

func leakScene(name string, over, by time.Duration, change func(p *detectionPlay)) detectionScenario {
	return detectionScenario{
		name: name, group: groupFault, usual: shortUsual,
		world: func(w *sceneWorld) { w.keep("checkout", "orders") },
		want:  detectionAnswer{on: onApp("shop", "orders"), also: callersOfOrders, within: by, tell: true, toldWithin: by, notices: 4, recovers: true},
		play: func(p *detectionPlay) {
			p.w.app("orders").memory = leaks(p.broke, over, 0.3)
			change(p)
		},
	}
}

var memoryLeakScenes = []detectionScenario{
	leakScene("内存六小时漏到上限", 6*time.Hour, 5*time.Hour+30*time.Minute, func(p *detectionPlay) {
		killedAtLimit(p, "orders", p.broke.Add(6*time.Hour), 10*time.Second)
		p.longRun(6*time.Hour + 5*time.Minute)
		p.steady(40 * time.Minute)
	}),
	leakScene("内存两天漏到上限", 48*time.Hour, 42*time.Hour, func(p *detectionPlay) {
		killedAtLimit(p, "orders", p.broke.Add(48*time.Hour), 10*time.Second)
		p.longRun(48*time.Hour + 5*time.Minute)
		p.steady(40 * time.Minute)
	}),
	{
		name: "四个副本一起漏，快慢不一", group: groupFault, usual: shortUsual,
		world: func(w *sceneWorld) { w.keep("checkout", "orders"); w.app("orders").want = 4 },
		want: detectionAnswer{on: onApp("shop", "orders"), also: callersOfOrders, within: 7*time.Hour + 15*time.Minute, tell: true, toldWithin: 7*time.Hour + 15*time.Minute,
			notices: 4, recovers: true},
		play: func(p *detectionPlay) {
			a, slower := p.w.app("orders"), map[*scenePod]float64{}
			for i, pod := range a.pods {
				slower[pod] = 1 + 0.06*float64(i)
			}
			a.memory = func(pod *scenePod, up time.Duration, now time.Time) float64 {
				return leaks(p.broke, time.Duration(float64(8*time.Hour)*max(slower[pod], 1)), 0.3)(pod, up, now)
			}
			p.longRun(7*time.Hour + 50*time.Minute)
			a.replaceAll(time.Now()) // 人收到之后重启了，修好的版本
			p.heal()
			p.steady(40 * time.Minute)
		},
	},
	leakScene("内存漏到一半主控重启", 8*time.Hour, 7*time.Hour+15*time.Minute, func(p *detectionPlay) {
		killedAtLimit(p, "orders", p.broke.Add(8*time.Hour), 10*time.Second)
		p.longRun(5 * time.Hour)
		p.masterDown(time.Minute)
		p.longRun(3*time.Hour + 5*time.Minute)
		p.steady(40 * time.Minute)
	}),
	{
		name: "内存漏着的时候发布了新版本，新版本也漏", group: groupFault, usual: shortUsual,
		world: func(w *sceneWorld) { w.keep("checkout", "orders") },
		// 四小时发布，换了 Pod 从头涨；新的再过八小时到上限
		want: detectionAnswer{on: onApp("shop", "orders"), also: callersOfOrders, within: 11*time.Hour + 15*time.Minute, tell: true, toldWithin: 11*time.Hour + 15*time.Minute,
			notices: 4, recovers: true},
		play: func(p *detectionPlay) {
			a := p.w.app("orders")
			a.memory = leaks(p.broke, 8*time.Hour, 0.3)
			p.coarse(4 * time.Hour)
			a.release(time.Now(), nil)
			p.longRun(7*time.Hour + 30*time.Minute)
			a.replaceAll(time.Now())
			p.heal()
			p.steady(40 * time.Minute)
		},
	},
}

func steadyScene(name string, lasts time.Duration, memory func(p *detectionPlay) func(*scenePod, time.Duration, time.Time) float64) detectionScenario {
	return detectionScenario{
		name: name, group: groupNormal, usual: shortUsual, world: func(w *sceneWorld) { w.keep("checkout", "orders") },
		play: func(p *detectionPlay) {
			p.w.app("orders").memory = memory(p)
			p.coarse(lasts)
		},
	}
}

// cycles 一圈 every，其中 rise 这么久匀速从 low 涨到 high，之后落回来
func cycles(at time.Time, every, rise time.Duration, low, high float64) func(*scenePod, time.Duration, time.Time) float64 {
	return func(_ *scenePod, _ time.Duration, now time.Time) float64 {
		if in := now.Sub(at) % every; in >= 0 && in < rise {
			return low + (high-low)*in.Seconds()/rise.Seconds()
		}
		return low
	}
}

var memorySteadyScenes = []detectionScenario{
	{
		name: "发布后内存涨三个小时，停在八成多", group: groupNormal, usual: shortUsual, world: func(w *sceneWorld) { w.keep("checkout", "orders") },
		play: func(p *detectionPlay) {
			a := p.w.app("orders")
			a.memory = func(_ *scenePod, up time.Duration, _ time.Time) float64 { return 0.3 + 0.55*(1-math.Exp(-up.Hours())) }
			a.release(time.Now(), nil)
			p.coarse(12 * time.Hour)
		},
	},
	steadyScene("垃圾回收：内存三个半小时涨到八成多，回收后落回来", 24*time.Hour, func(p *detectionPlay) func(*scenePod, time.Duration, time.Time) float64 {
		return cycles(p.broke, 3*time.Hour+40*time.Minute, 3*time.Hour+30*time.Minute, 0.35, 0.86)
	}),
	steadyScene("内存每天白天涨到八成半，夜里回落", 50*time.Hour, func(*detectionPlay) func(*scenePod, time.Duration, time.Time) float64 {
		return func(_ *scenePod, _ time.Duration, now time.Time) float64 { // 上午九点最低，晚上九点最高
			return 0.6 - 0.25*math.Cos(2*math.Pi*now.Sub(now.Truncate(24*time.Hour).Add(9*time.Hour)).Hours()/24)
		}
	}),
	steadyScene("内存一次跳上去，之后平着", 14*time.Hour, func(p *detectionPlay) func(*scenePod, time.Duration, time.Time) float64 {
		return func(_ *scenePod, _ time.Duration, now time.Time) float64 {
			return steps(p.broke.Add(time.Hour), 0.3, 0.85)(now)
		}
	}),
	steadyScene("内存跟着定时批处理涨两个半小时又放掉", 26*time.Hour, func(p *detectionPlay) func(*scenePod, time.Duration, time.Time) float64 {
		return cycles(p.broke.Add(time.Hour), 12*time.Hour, 150*time.Minute, 0.3, 0.9)
	}),
	steadyScene("内存涨得很慢，离上限还有好几天", 40*time.Hour, func(p *detectionPlay) func(*scenePod, time.Duration, time.Time) float64 {
		return func(pod *scenePod, up time.Duration, now time.Time) float64 {
			return leaks(p.broke, 6*24*time.Hour, 0.3)(pod, up, now)
		}
	}),
	{
		name: "快照断了两个半小时，回来时内存高了一截", group: groupDataGap, usual: shortUsual, want: detectionAnswer{notices: 2}, // 失联与回来各一条 world: func(w *sceneWorld) { w.keep("checkout", "orders") },
		play: func(p *detectionPlay) {
			p.w.app("orders").memory = func(_ *scenePod, _ time.Duration, now time.Time) float64 {
				return steps(p.broke.Add(3*time.Hour), 0.5, 0.86)(now)
			}
			p.coarse(2 * time.Hour)
			p.agentGone(150 * time.Minute)
			p.coarse(8 * time.Hour)
		},
	},
}
