package scenarios

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// poolOdd 结账服务的连接池这一刻算不算异常
func (p *detectionPlay) poolOdd() *aiops.AnomalyResult {
	base := p.engine.GetBaseline(p.c.id, "shop/service/checkout@prod")
	if base == nil {
		return nil
	}
	for _, a := range base.Anomalies {
		if a.MetricName == aiops.MetricDBPoolSaturated && a.IsAnomaly {
			return a
		}
	}
	return nil
}

// 连接池占满一小时再松开：占满的时候判异常、开事件；松开之后回到原来的样子，一次都不再判
// （占满得够久，那一段已经被学成平时，松开就成了「比平时低」）
func TestPool_ReleasedAfterAnHourIsNotOdd(t *testing.T) {
	if withoutRace.Rerun(t, "TestPool_ReleasedAfterAnHourIsNotOdd") {
		return
	}
	out := playDetection(t, detectionScenario{name: "连接池占满一小时再松开", group: groupFault, usual: shortUsual,
		world: func(w *sceneWorld) { w.app("checkout").pool = func(time.Time) float64 { return 0 } },
		play: func(p *detectionPlay) {
			if odd := p.poolOdd(); odd != nil {
				t.Errorf("还没占满就判异常：%+v", odd)
			}
			p.w.app("checkout").pool = during(p.broke, time.Hour, 0, 1)
			for time.Since(p.broke) < time.Hour {
				p.live(liveStep)
				if since := time.Since(p.broke); since > time.Minute && p.poolOdd() == nil {
					t.Errorf("占满 %s 了没判异常", spanText(since))
				}
			}
			p.healed = time.Now()
			odd := 0
			for time.Since(p.healed) < 30*time.Minute {
				p.live(liveStep)
				if a := p.poolOdd(); a != nil && a.CurrentValue == 0 { // 遥测半分钟刷新一次：开头一两轮读到的还是占满的数
					odd++
					t.Logf("松开 %s 后判异常：现在 %v、平时 %.2f", spanText(time.Since(p.healed)), a.CurrentValue, a.Baseline)
				}
			}
			if odd > 0 {
				t.Errorf("松开之后还有 %d 轮判异常", odd)
			}
		}})
	if inc := onlyIncident(t, out); len(inc.recovered) != 1 || inc.recovered[0].Before(out.healed) {
		t.Errorf("松开在 %s，写已恢复 %v", spanText(out.healed.Sub(out.broke)), inc.recovered)
	}
}
