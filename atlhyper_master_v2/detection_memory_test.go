package atlhyper_master_v2

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 容器内存撑满被终止、马上又起来了，走完整条路（真的库与各服务）：告诉人一次，24 小时里不每次都发
func TestMemoryKill_ToldOnce(t *testing.T) {
	if withoutRace.Rerun(t, "TestMemoryKill_ToldOnce") {
		return
	}
	// kill 第 i 个副本在 at 被终止一次，十秒后又起来
	kill := func(p *detectionPlay, i int, reason string) {
		pod := p.w.app("catalog").pods[i]
		pod.life = diesOnce(time.Now(), 10*time.Second, reason, pod.life)
	}
	for _, c := range []struct {
		name string
		play func(p *detectionPlay)
		told []time.Duration // 各条通知最晚在出事之后多久
	}{
		{"只有一次：一条，不另发恢复", func(p *detectionPlay) {
			kill(p, 0, "OOMKilled")
			p.steady(7 * time.Hour)
		}, []time.Duration{4 * time.Minute}},
		{"两个副本前后脚被终止：算一起", func(p *detectionPlay) {
			kill(p, 0, "OOMKilled")
			p.steady(3 * time.Minute)
			kill(p, 1, "OOMKilled")
			p.steady(time.Hour)
		}, []time.Duration{4 * time.Minute}},
		{"八小时一次，一天三次，第二天又来：第一天一条，第二天一条", func(p *detectionPlay) {
			for range 4 {
				kill(p, 0, "OOMKilled")
				p.coarse(8 * time.Hour)
			}
		}, []time.Duration{4 * time.Minute, 24*time.Hour + 4*time.Minute}},
		{"告诉过之后主控重启，又来一次：不再发", func(p *detectionPlay) {
			kill(p, 0, "OOMKilled")
			p.coarse(8 * time.Hour)
			p.masterDown(time.Minute)
			kill(p, 0, "OOMKilled")
			p.steady(time.Hour)
		}, []time.Duration{4 * time.Minute}},
		{"刚告诉过、还没写成已恢复时主控重启：不再发", func(p *detectionPlay) {
			kill(p, 0, "OOMKilled")
			p.live(4 * time.Minute)
			p.masterDown(time.Minute)
			p.steady(7 * time.Hour)
		}, []time.Duration{4 * time.Minute}},
		{"两小时一次：第三次按反复出现发一条", func(p *detectionPlay) {
			for range 3 {
				kill(p, 0, "OOMKilled")
				p.steady(2 * time.Hour)
			}
		}, []time.Duration{4 * time.Minute, 4*time.Hour + 4*time.Minute}},
		{"关掉「容器出问题」：不通知", func(p *detectionPlay) {
			if _, err := p.detectors.Set(context.Background(), model.DetectorContainer, false); err != nil {
				t.Error(err)
			}
			kill(p, 0, "OOMKilled")
			p.steady(time.Hour)
		}, nil},
		{"不是内存的原因、崩一次就好：不通知", func(p *detectionPlay) {
			kill(p, 0, "Error")
			p.steady(time.Hour)
		}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := playDetection(t, detectionScenario{name: "内存撑满：" + c.name, group: groupFault, usual: shortUsual, world: func(w *sceneWorld) { w.app("catalog").want = 4 }, play: c.play})
			for _, l := range out.told {
				t.Logf("%s 通知：%s", spanText(l.at.Sub(out.broke)), strings.SplitN(fmt.Sprint(l.detail), "\n", 2)[0])
			}
			for _, inc := range out.incidents {
				t.Log(describeIncident(inc, out))
			}
			if len(out.told) != len(c.told) {
				t.Fatalf("应发 %d 条，发了 %d 条", len(c.told), len(out.told))
			}
			for i, by := range c.told {
				if took := out.told[i].at.Sub(out.broke); took > by || took < by-4*time.Minute {
					t.Errorf("第 %d 条在 %v，应在 %v 之前四分钟里", i+1, took, by)
				}
			}
			if len(c.told) > 0 {
				first := fmt.Sprint(out.told[0].detail)
				for _, words := range []string{"容器 catalog 内存到了上限 512Mi", "被系统终止", "已经自己起来了", "先看它的内存曲线"} {
					if !strings.Contains(first, words) {
						t.Errorf("第一条里应有「%s」", words)
					}
				}
			}
		})
	}
}
