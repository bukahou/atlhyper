package atlhyper_master_v2

import (
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 一个服务坏了半小时、好了四十分钟又坏：第二次通知里写的平时、平时的范围（发布时记下的上沿取自它）还是没坏时的样子，
// 不把刚坏的那一段算进平时。中间主控重启过也一样
func TestUsual_TroubleJustNowIsNotUsual(t *testing.T) {
	const really = 0.2 // 没坏时每一百个请求失败几个
	for _, restart := range []bool{false, true} {
		t.Run(fmt.Sprintf("主控重启 %v", restart), func(t *testing.T) {
			t.Parallel()
			var ranges []string
			out := playDetection(t, detectionScenario{name: fmt.Sprint("刚坏过又坏，主控重启 ", restart), group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
				a := p.w.app("catalog")
				a.failing = really / 100
				look := func(when string) {
					for _, st := range p.engine.GetBaseline("east", aiops.ServiceKey("shop", "catalog", "prod")).States {
						if r := aiops.UsualRangeOf(st); st.MetricName == "apm_error_rate" && r.High > 0.03 {
							ranges = append(ranges, fmt.Sprintf("%s：平时的上沿 %.1f%%", when, r.High*100))
						}
					}
				}
				a.fails = steps(p.broke, a.failing, 0.3)
				p.live(20 * time.Minute)
				look("第一次坏着")
				if restart {
					p.masterDown(30 * time.Second)
				}
				p.live(10 * time.Minute)
				a.fails = steps(time.Now(), 0.3, a.failing)
				p.live(40 * time.Minute)
				look("好了四十分钟")
				a.fails = steps(time.Now(), a.failing, 0.09)
				p.live(25 * time.Minute)
				look("第二次坏着")
			}})
			for _, r := range ranges {
				t.Error(r)
			}
			second := false
			for _, l := range out.told {
				for _, line := range titlesOf(fmt.Sprint(l.detail)) {
					m := usualFailing.FindStringSubmatch(line)
					if m == nil {
						continue
					}
					second = second || l.at.Sub(out.broke) > 70*time.Minute
					if parseNumber(m[1]) > 5*really {
						t.Errorf("%s 平时写成了 %s%%：%s", spanText(l.at.Sub(out.broke)), m[1], line)
					}
				}
			}
			if !second {
				t.Error("第二次坏没写平时多少")
			}
		})
	}
}
