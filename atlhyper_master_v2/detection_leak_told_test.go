package atlhyper_master_v2

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 内存快到上限，走完整条路（真的库与各服务）：第一次说一条，之后一天一次；怎么结束的写明白；关掉就不说
func TestMemoryFilling_Told(t *testing.T) {
	if withoutRace.Rerun(t, "TestMemoryFilling_Told") {
		return
	}
	leak := func(p *detectionPlay, over time.Duration) { p.w.app("orders").memory = leaks(p.broke, over, 0.3) }
	stops := func(p *detectionPlay, at float64) { // 从此停在 at
		p.w.app("orders").memory = func(*scenePod, time.Duration, time.Time) float64 { return at }
	}
	const firstSays = "容器 orders 的内存一直在涨：现在"
	for _, c := range []struct {
		name string
		play func(p *detectionPlay)
		told []string // 各条通知里该有的话
		one  bool     // 只有一个副本
	}{
		{"八小时到上限，说了之后不再涨了", func(p *detectionPlay) {
			leak(p, 8*time.Hour)
			p.coarse(7 * time.Hour)
			stops(p, 0.9)
			p.coarse(4 * time.Hour)
		}, []string{firstSays, "容器 orders 的内存不再涨了"}, false},
		{"说了之后重启", func(p *detectionPlay) {
			leak(p, 8*time.Hour)
			p.coarse(7 * time.Hour)
			p.w.app("orders").replaceAll(time.Now())
			p.coarse(time.Hour)
		}, []string{firstSays, "重启了或换了新的 Pod，内存从头算起"}, false},
		{"说了之后调高上限", func(p *detectionPlay) {
			leak(p, 8*time.Hour)
			p.coarse(7 * time.Hour)
			a := p.w.app("orders")
			a.release(time.Now(), nil)
			a.limits = map[int]string{a.rev: "1Gi"}
			p.coarse(time.Hour)
		}, []string{firstSays, "内存上限从 512Mi 调到了 1Gi"}, false},
		{"说了之后主控重启、又接着涨到上限：同一起，不重复说", func(p *detectionPlay) {
			leak(p, 8*time.Hour)
			killedAtLimit(p, "orders", p.broke.Add(8*time.Hour), 10*time.Second)
			p.coarse(7*time.Hour + 20*time.Minute)
			p.masterDown(time.Minute)
			p.coarse(35 * time.Minute)
			p.steady(time.Hour)
		}, []string{firstSays, "容器 orders 内存到了上限 512Mi", ""}, false},
		{name: "只有一个副本、起得慢，说了之后涨到上限：写明被终止了", one: true, play: func(p *detectionPlay) {
			leak(p, 8*time.Hour)
			p.w.app("orders").pods[0].life = diesOnce(p.broke.Add(8*time.Hour), 4*time.Minute, aiops.ReasonOOMKilled, p.w.app("orders").pods[0].life)
			p.coarse(7*time.Hour + 50*time.Minute)
			p.steady(time.Hour)
		}, told: []string{firstSays, "容器 orders 内存到了上限 512Mi", ""}},
		{name: "两个半小时就涨满：来不及提前说，只说被终止了", play: func(p *detectionPlay) {
			leak(p, 150*time.Minute)
			killedAtLimit(p, "orders", p.broke.Add(150*time.Minute), 10*time.Second)
			p.coarse(140 * time.Minute)
			p.steady(time.Hour)
		}, told: []string{"容器 orders 内存到了上限 512Mi"}},
		{"涨得慢、一直没处理：一天提醒一次", func(p *detectionPlay) {
			leak(p, 60*time.Hour)
			p.coarse(59 * time.Hour)
		}, []string{firstSays, firstSays}, false},
		{"关掉这一项：不说", func(p *detectionPlay) {
			if _, err := p.detectors.Set(context.Background(), model.DetectorMemoryFilling, false); err != nil {
				t.Error(err)
			}
			leak(p, 8*time.Hour)
			p.coarse(7*time.Hour + 40*time.Minute)
		}, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var evidence *aiops.MemoryFilling
			out := playDetection(t, detectionScenario{name: "内存快到上限：" + c.name, group: groupFault, usual: shortUsual, world: func(w *sceneWorld) {
				if w.keep("checkout", "orders"); c.one {
					w.app("orders").want = 1
				}
			},
				play: func(p *detectionPlay) {
					c.play(p)
					evidence = memoryEvidence(p)
				}})
			for _, l := range out.told {
				t.Logf("%s 通知：%s", spanText(l.at.Sub(out.broke)), fmt.Sprint(l.detail))
			}
			for _, inc := range out.incidents {
				t.Log(describeIncident(inc, out))
			}
			if len(out.told) != len(c.told) {
				t.Fatalf("应发 %d 条，发了 %d 条", len(c.told), len(out.told))
			}
			for i, words := range c.told {
				if !strings.Contains(fmt.Sprint(out.told[i].detail), words) {
					t.Errorf("第 %d 条里应有「%s」", i+1, words)
				}
			}
			if len(c.told) == 0 || !strings.Contains(c.told[0], firstSays) {
				return // 没提前说的，证据里没有那几个数
			}
			switch {
			case evidence == nil:
				t.Error("事件的证据里没有那几个数")
			case evidence.LimitBytes != 512<<20 || evidence.PerHourBytes <= 0 || len(evidence.Curve.Bytes) < 30 || !evidence.FullTo.After(evidence.FullFrom):
				t.Errorf("事件的证据：%+v", evidence)
			}
		})
	}
}

// 六小时漏满一次、被终止、重启又漏：两天漏满八次，「快到上限」一天只说一次；被终止的照原来的规矩（一天一次，加上「反复出现」）
func TestMemoryFilling_LeaksAgainAndAgain(t *testing.T) {
	if withoutRace.Rerun(t, "TestMemoryFilling_LeaksAgainAndAgain") {
		return
	}
	out := playDetection(t, detectionScenario{name: "内存快到上限：反复漏满", group: groupFault, usual: shortUsual, world: func(w *sceneWorld) { w.keep("checkout", "orders") }, play: func(p *detectionPlay) {
		a := p.w.app("orders")
		a.memory = leaks(p.broke, 6*time.Hour, 0.3)
		for i, pod := range a.pods {
			for n := range 8 {
				pod.life = diesOnce(p.broke.Add(time.Duration(n+1)*6*time.Hour+time.Duration(i)*10*time.Second), 25*time.Second, "OOMKilled", pod.life)
			}
		}
		p.coarse(48*time.Hour + 30*time.Minute)
	}})
	ahead, killed := 0, 0
	for _, l := range out.told {
		text := fmt.Sprint(l.detail)
		t.Logf("%s 通知：%s", spanText(l.at.Sub(out.broke)), text)
		if strings.Contains(text, "的内存一直在涨") {
			ahead++
		}
		if strings.Contains(text, "被系统终止；") {
			killed++
		}
	}
	if ahead != 2 || killed != 2 || len(out.told) > 9 {
		t.Errorf("两天里「快到上限」%d 条、「被终止」%d 条、一共 %d 条，应为 2、2、不超过 9", ahead, killed, len(out.told))
	}
}

// memoryEvidence 事件的证据里「内存快到上限」的那几个数
func memoryEvidence(p *detectionPlay) *aiops.MemoryFilling {
	incidents, _, err := p.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{ClusterID: "east", Limit: 50})
	p.must(err)
	for _, inc := range incidents {
		signals, err := p.db.AIOpsIncident.GetSignals(context.Background(), inc.ID)
		p.must(err)
		for _, s := range signals {
			if m := aiops.ParseMemoryFilling(s.MemoryJSON); m != nil {
				return m
			}
		}
	}
	return nil
}
