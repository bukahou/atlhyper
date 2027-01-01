package atlhyper_master_v2

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// Station 重启之后存储没起来：K8s 的状态在来，链路、日志、指标、SLO 一份都没有，也没有上一份可沿用

// storeGone Station 换了进程，存储过了 d 才就绪；masterRestart：主控也在头一分钟里重启
func (p *detectionPlay) storeGone(d time.Duration, masterRestart bool) {
	p.c.run, p.c.seq = p.c.run+"+", 0
	p.w.setStoreDown(true)
	p.steady(time.Minute)
	if masterRestart {
		p.masterDown(30 * time.Second)
	}
	p.steady(d - time.Minute)
	p.w.setStoreDown(false)
}

func (w *sceneWorld) setStoreDown(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.storeDown, w.queriesFail, w.otel = on, on, nil
}

// learned 这几个对象的基线各学了多少个点：服务（带 K8s Service 的）、入口、集群的错误日志
func (p *detectionPlay) learned() map[string]int64 {
	points := map[string]int64{}
	for _, entity := range []string{checkoutService, aiops.IngressEntityKey("web/front"), "_cluster/logs/global"} {
		points[entity] = 0
		for _, s := range p.engine.GetBaseline("east", entity).States {
			points[entity] += s.Count
		}
	}
	return points
}

// 平时：不当成服务没了、没有请求了，学到的平时留着。断满十分钟告诉人一条，回来再一条；三分钟就起来的不说。
// 主控在这中间也重启了、不知道以前来过数据的，照样要说
func TestStoreDown_Calm(t *testing.T) {
	for _, c := range []struct {
		name          string
		gone          time.Duration
		masterRestart bool
		told          int
	}{
		{"三分钟后就绪", 3 * time.Minute, false, 0},
		{"四十分钟后就绪", 40 * time.Minute, false, 2},
		{"四十分钟后就绪，主控也重启了", 40 * time.Minute, true, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := playDetection(t, detectionScenario{name: "存储没起来：" + c.name, group: groupDataGap, usual: shortUsual, play: func(p *detectionPlay) {
				before := p.learned()
				p.storeGone(c.gone, c.masterRestart)
				after := p.learned()
				for entity, points := range before {
					if points == 0 || after[entity] < points*9/10 { // 主控重启时最近一分钟的还没落库
						t.Errorf("%s 学到的平时没了：之前 %d 个点，之后 %d 个", entity, points, after[entity])
					}
				}
				p.steady(30 * time.Minute)
			}})
			for _, inc := range out.incidents {
				t.Errorf("什么都没坏，却开了 %s", inc.subject)
			}
			if len(out.told) != c.told {
				t.Errorf("告诉人 %d 条，要 %d 条：%+v", len(out.told), c.told, out.told)
			}
		})
	}
}

// 事件开着时：数据没有了不等于好了。停在原处，写明服务统计没采到；数据回来、真好了才写恢复
func TestStoreDown_OpenIncidentStays(t *testing.T) {
	t.Parallel()
	out := playDetection(t, detectionScenario{name: "事件开着时存储没起来", group: groupDataGap, usual: shortUsual, play: func(p *detectionPlay) {
		p.w.app("checkout").fails = steps(p.broke, 0.002, 0.2)
		p.live(15 * time.Minute)
		p.storeGone(40*time.Minute, false)
		all, _, err := p.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{ClusterID: "east", Limit: 20})
		p.must(err)
		open := 0
		for _, inc := range all {
			if inc.Subject != checkoutService {
				continue
			}
			open++
			if inc.State != aiops.StateWarning && inc.State != aiops.StateIncident {
				t.Errorf("读不到数据的时候写成了 %s", inc.State)
			}
			if len(inc.EvidenceGaps) == 0 {
				t.Error("没写明服务统计没采到")
			}
		}
		if open != 1 {
			t.Errorf("checkout 应当有一起开着的，有 %d 起", open)
		}
		p.steady(20 * time.Minute)
		p.heal()
		p.steady(35 * time.Minute)
	}})
	for _, inc := range out.incidents {
		if len(inc.recovered) != 1 || inc.recovered[0].Before(out.healed) {
			t.Errorf("%s 写成恢复的时刻 %v，修好是 %v", inc.subject, inc.recovered, out.healed)
		}
	}
}
