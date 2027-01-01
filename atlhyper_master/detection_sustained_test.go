package atlhyper_master

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/incidents/chain"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 「持续变差」走完整条路（真的库与各服务）：主控重启、关掉开关、发布之后从什么时候起

// slowCheckout 结账服务从出事起慢一倍；during 出事之后做什么；修好之后再放三十五分钟
func slowCheckout(name string, during func(p *detectionPlay)) detectionScenario {
	return detectionScenario{name: name, group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
		p.w.app("checkout").slower = steps(p.broke, 1, 2)
		during(p)
		p.heal()
		p.steady(35 * time.Minute)
	}}
}

func onlyIncident(t *testing.T, out detectionOutcome) *openedIncident {
	t.Helper()
	if len(out.incidents) != 1 || out.incidents[0].subject != "shop/service/checkout@prod" {
		for _, inc := range out.incidents {
			t.Logf("%s %s 开", inc.subject, spanText(inc.at.Sub(out.broke)))
		}
		t.Fatalf("应只开结账服务一起，开了 %d 起", len(out.incidents))
	}
	return out.incidents[0]
}

// 事件开着时主控重启、又过了两个小时：还是那一起，没好之前不写已恢复（出事那几个小时的坏值不当平时），修好之后写一次
func TestSustained_MasterRestartKeepsIncident(t *testing.T) {
	if withoutRace.Rerun(t, "TestSustained_MasterRestartKeepsIncident") {
		return
	}
	out := playDetection(t, slowCheckout("持续变差：事件开着时主控重启", func(p *detectionPlay) {
		p.live(25 * time.Minute)
		p.masterDown(time.Minute)
		p.steady(2*time.Hour + 20*time.Minute)
	}))
	inc := onlyIncident(t, out)
	if took := inc.at.Sub(out.broke); took > 15*time.Minute {
		t.Errorf("%v 才开", took)
	}
	if len(inc.recovered) != 1 || inc.recovered[0].Before(out.healed) || inc.recovered[0].After(out.healed.Add(25*time.Minute)) {
		t.Errorf("修好在 %s，写已恢复 %v", spanText(out.healed.Sub(out.broke)), inc.recovered)
	}
}

// 还没开就重启：从头看，最多晚一个十分钟
func TestSustained_MasterRestartBeforeOpening(t *testing.T) {
	if withoutRace.Rerun(t, "TestSustained_MasterRestartBeforeOpening") {
		return
	}
	out := playDetection(t, slowCheckout("持续变差：还没开事件时主控重启", func(p *detectionPlay) {
		p.live(6 * time.Minute)
		p.masterDown(time.Minute)
		p.steady(50 * time.Minute)
	}))
	if took := onlyIncident(t, out).at.Sub(out.broke); took > 25*time.Minute {
		t.Errorf("%v 才开", took)
	}
}

// 关掉这一项：不开；别的检测照旧
func TestSustained_SwitchedOff(t *testing.T) {
	if withoutRace.Rerun(t, "TestSustained_SwitchedOff") {
		return
	}
	out := playDetection(t, slowCheckout("持续变差：开关关着", func(p *detectionPlay) {
		if _, err := p.detectors.Set(context.Background(), model.DetectorSustained, false); err != nil {
			t.Error(err)
		}
		p.steady(40 * time.Minute)
	}))
	if len(out.incidents) != 0 {
		t.Errorf("关着还开了 %d 起", len(out.incidents))
	}
}

// 发布两分钟后变差：事件从变差那一刻算起，离发布几分钟（事件页「先看这次发布」只看开始前三十分钟）；
// 服务的事件认得出是哪个工作负载；证据里有现在、前几天与变差之前的数
func TestSustained_AfterRelease(t *testing.T) {
	if withoutRace.Rerun(t, "TestSustained_AfterRelease") {
		return
	}
	var started time.Time
	var usual *aiops.WorseThanUsual
	sc := detectionScenario{name: "持续变差：发布之后", group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
		a := p.w.app("checkout")
		a.release(p.broke, nil)
		a.slower = steps(p.broke.Add(2*time.Minute), 1, 2)
		p.live(20 * time.Minute)
		open, _, err := p.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{ClusterID: "east", Limit: 10})
		if err != nil || len(open) != 1 {
			t.Errorf("开着的事件：%d 起 %v", len(open), err)
			return
		}
		started = open[0].StartedAt
		snap, err := p.store.GetSnapshot("east")
		if err != nil || !chain.SubjectKeys(open[0].Subject, snap)["shop/deployment/checkout"] {
			t.Errorf("认不出 %s 是哪个工作负载：%v", open[0].Subject, err)
		}
		signals, err := p.db.AIOpsIncident.GetSignals(context.Background(), open[0].ID)
		if err != nil {
			t.Error(err)
		}
		for _, s := range signals {
			if s.Metric == aiops.MetricSustainedLatency {
				usual = aiops.ParseWorseThanUsual(s.UsualJSON)
				if !strings.Contains(s.ModelDetail, "前 7 天这个时候") {
					t.Errorf("给模型的：%s", s.ModelDetail)
				}
			}
		}
	}}
	out := playDetection(t, sc)
	// 发布之后第 2 分钟起变慢；半分钟一格的请求记在格尾，早半分钟
	if late := started.Sub(out.broke); late < 90*time.Second || late > 3*time.Minute {
		t.Errorf("事件从发布之后 %v 算起", late)
	}
	if usual == nil || usual.Now == nil || usual.SameTime == nil || usual.Earlier == nil || usual.Days != 7 || *usual.Now < 1.6*max(*usual.SameTime, *usual.Earlier) {
		t.Errorf("几个数：%+v", usual)
	}
}
