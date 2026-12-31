package atlhyper_master_v2

import (
	"testing"
	"time"
)

// 最后几个请求正好失败、之后再没有人访问：入口与服务都没有新的请求可判，事件照样写成恢复，不一直开着
func TestEntryQuiet_Recovers(t *testing.T) {
	t.Parallel()
	const quiet = 8 * time.Minute
	out := playDetection(t, detectionScenario{name: "最后几个请求失败之后没人访问", group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
		front := p.w.app("front")
		front.fails = steps(p.broke, 0.002, 0.6)
		p.live(quiet)
		front.fails, p.healed = nil, time.Now()
		for _, a := range p.w.apps {
			a.rate = steps(p.healed, 1, 0)
		}
		p.steady(80 * time.Minute)
	}})
	entries := out.ofSubject("web/ingress/front")
	if len(entries) == 0 {
		t.Fatal("入口多数请求失败，应当开一起")
	}
	for _, inc := range out.incidents {
		if inc.at.After(out.healed) {
			continue
		}
		if len(inc.recovered) != 1 || inc.recovered[0].Before(out.healed) {
			t.Errorf("%s 写成恢复的时刻 %v，最后一个请求是 %v", inc.subject, inc.recovered, out.healed)
		}
	}
}
