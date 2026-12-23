package atlhyper_master_v2

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// toldAbout 放完之后关于「监控数据断了」的通知：各在第几分钟、是哪一种
func toldAbout(t *testing.T, name string, play func(p *detectionPlay)) (gap []string, all int) {
	t.Helper()
	out := playDetection(t, detectionScenario{name: name, play: play})
	for _, l := range out.told {
		if text := fmt.Sprint(l.detail); strings.Contains(text, "监控数据断了") {
			kind := "断"
			if strings.Contains(text, "监控数据又有了") {
				kind = "恢复"
			}
			gap = append(gap, fmt.Sprintf("%s@%d分", kind, int(l.at.Sub(out.broke).Minutes())))
		}
	}
	return gap, len(out.told)
}

// 断一次说两句：断了、恢复了。主控重启、Agent 重启或失联、断断续续都不多说
func TestTelemetryGapNotice(t *testing.T) {
	if withoutRace.Rerun(t, "TestTelemetryGapNotice") {
		return
	}
	for _, tc := range []struct {
		name string
		play func(p *detectionPlay)
		gap  string
		all  int // 连同别的（Agent 失联）一共几条
	}{
		{"断着的时候主控重启", func(p *detectionPlay) {
			p.w.setGap(false, true)
			p.steady(20 * time.Minute)
			p.restart(time.Minute)
			p.steady(20 * time.Minute)
			p.w.setGap(false, false)
			p.steady(20 * time.Minute)
		}, "断@10分 恢复@47分", 2},
		{"断到第八分钟主控重启", func(p *detectionPlay) {
			p.w.setGap(false, true)
			p.steady(8 * time.Minute)
			p.restart(time.Minute)
			p.steady(20 * time.Minute)
		}, "断@15分", 1},
		{"数据一直好着，主控重启", func(p *detectionPlay) {
			p.restart(time.Minute)
			p.steady(20 * time.Minute)
		}, "", 0},
		{"数据一直好着，Agent 重启", func(p *detectionPlay) {
			p.agentGone(time.Minute)
			p.steady(20 * time.Minute)
		}, "", 0},
		{"数据一直好着，Agent 失联半小时", func(p *detectionPlay) {
			p.agentGone(30 * time.Minute)
			p.steady(20 * time.Minute)
		}, "", 2},
		{"采集器与 Agent 一起停了，一起回来", func(p *detectionPlay) {
			p.w.setGap(false, true)
			p.agentGone(30 * time.Minute)
			p.w.setGap(false, false)
			p.steady(20 * time.Minute)
		}, "", 2},
		{"断十二分钟通两分钟，反复五次", func(p *detectionPlay) {
			for range 5 {
				p.w.setGap(false, true)
				p.steady(12 * time.Minute)
				p.w.setGap(false, false)
				p.steady(2 * time.Minute)
			}
			p.steady(20 * time.Minute)
		}, "断@10分 恢复@73分", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			gap, all := toldAbout(t, tc.name, tc.play)
			if got := strings.Join(gap, " "); got != tc.gap || all != tc.all {
				t.Errorf("通知 [%s]、一共 %d 条，要 [%s]、%d 条", got, all, tc.gap, tc.all)
			}
		})
	}
}
