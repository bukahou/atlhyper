package atlhyper_master_v2

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 发布卡住走完整条路（真的库与各服务）：什么时候告诉人、说了什么、不多发
func TestStuckRollout_Told(t *testing.T) {
	if withoutRace.Rerun(t, "TestStuckRollout_Told") {
		return
	}
	neverReadyPod := func(created time.Time) podLife {
		return losesReady(created.Add(5*time.Second), startsIn(created, 24*time.Hour))
	}
	for _, c := range []struct {
		name    string
		during  func(p *detectionPlay)
		told    []string      // 每条通知里要有的话
		between time.Duration // 第一条在出事之后多久以内
	}{
		{"起来了一直没就绪：到期限发一条，好了发一条", func(p *detectionPlay) {
			p.w.app("catalog").release(p.broke, neverReadyPod)
			p.steady(25 * time.Minute)
		}, []string{"发布卡住：新版本 10 分钟没起来，旧版本还在接请求；容器 catalog 在运行，就绪检查一直没过", "恢复"}, 11 * time.Minute},
		{"卡了十二个小时没人管：不隔几个小时催一次", func(p *detectionPlay) {
			p.w.app("catalog").release(p.broke, neverReadyPod)
			p.coarse(12 * time.Hour)
		}, []string{"发布卡住", "恢复"}, 12 * time.Minute},
		{"通知过之后主控重启：不再发一遍", func(p *detectionPlay) {
			p.w.app("catalog").release(p.broke, neverReadyPod)
			p.steady(13 * time.Minute)
			p.masterDown(time.Minute)
			p.steady(20 * time.Minute)
		}, []string{"发布卡住", "恢复"}, 11 * time.Minute},
		{"拉不到镜像早就通知过了：只是又重了一档、到期限卡住了，都不再发", func(p *detectionPlay) {
			p.w.app("catalog").release(p.broke, neverPulls)
			p.steady(30 * time.Minute)
		}, []string{"新版本起不来，旧版本还在接请求；容器拉不到镜像", "一共坏了"}, 9 * time.Minute},
		{"关掉这一项：不通知", func(p *detectionPlay) {
			if _, err := p.detectors.Set(context.Background(), model.DetectorRolloutStuck, false); err != nil {
				t.Error(err)
			}
			p.w.app("catalog").release(p.broke, neverReadyPod)
			p.steady(25 * time.Minute)
		}, nil, 0},
		{"一个副本要八分钟，换完要一刻多钟：一直有进展，不通知", func(p *detectionPlay) {
			p.w.app("catalog").release(p.broke, func(created time.Time) podLife { return startsIn(created, 8*time.Minute) })
			p.steady(25 * time.Minute)
		}, nil, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := playDetection(t, detectionScenario{name: "发布卡住：" + c.name, group: groupFault, usual: shortUsual,
				world: func(w *sceneWorld) { w.conditions = true },
				play: func(p *detectionPlay) {
					c.during(p)
					p.w.app("catalog").release(time.Now(), nil)
					p.heal()
					p.steady(25 * time.Minute)
				}})
			for _, l := range out.told {
				t.Logf("%s 通知：%s", spanText(l.at.Sub(out.broke)), strings.SplitN(fmt.Sprint(l.detail), "\n", 2)[0])
			}
			for _, inc := range out.incidents {
				t.Log(describeIncident(inc, out))
			}
			if len(out.told) != len(c.told) {
				t.Fatalf("应发 %d 条，发了 %d 条", len(c.told), len(out.told))
			}
			for i, words := range c.told {
				if !strings.Contains(fmt.Sprint(out.told[i].detail), words) {
					t.Errorf("第 %d 条应有「%s」", i+1, words)
				}
			}
			if len(c.told) > 0 && out.told[0].at.Sub(out.broke) > c.between {
				t.Errorf("%v 才告诉人", out.told[0].at.Sub(out.broke))
			}
		})
	}
}
