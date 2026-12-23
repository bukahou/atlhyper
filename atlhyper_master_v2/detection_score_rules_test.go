package atlhyper_master_v2

import (
	"strings"
	"testing"
	"time"
)

// 记分的规则：每种判定各举一例
func TestScoreDetection(t *testing.T) {
	broke := time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)
	after := func(m int) time.Time { return broke.Add(time.Duration(m) * time.Minute) }
	opened := func(subject string, m int, recovered ...int) *openedIncident {
		inc := &openedIncident{subject: subject, severity: "high", at: after(m)}
		for _, r := range recovered {
			inc.recovered = append(inc.recovered, after(r))
		}
		return inc
	}
	planned := opened("shop/deployment/cart", 3)
	planned.expected = true
	overdue := opened("shop/deployment/checkout", 1, 40)
	overdue.expected, overdue.overdue = true, after(6)
	lost := opened("shop/deployment/checkout", 2)
	lost.lost = after(35)
	fault := detectionAnswer{on: []string{"shop/deployment/checkout", "shop/service/checkout"}, also: []string{"web/service/front"}, within: 5 * time.Minute, tell: true, notices: 2, recovers: true}
	one := []flowLine{{at: after(7)}}
	for _, c := range []struct {
		name      string
		want      detectionAnswer
		incidents []*openedIncident
		early     []*openedIncident
		told      []flowLine
		verdicts  string
	}{
		{"开对了、告诉了、好了", fault, []*openedIncident{opened("shop/service/checkout@prod", 3, 40)}, nil, one, verdictRight},
		{"正好踩在最晚那一刻不算晚", fault, []*openedIncident{opened("shop/deployment/checkout", 5, 40)}, nil, one, verdictRight},
		{"跟着坏的也开了，不算误报", fault, []*openedIncident{opened("shop/deployment/checkout", 3, 40), opened("web/service/front@prod", 4)}, nil, one, verdictRight},
		{"什么都没开", fault, nil, nil, nil, "漏报 没告诉人"},
		{"只开在跟着坏的那个上", fault, []*openedIncident{opened("web/service/front@prod", 3)}, nil, one, verdictWrongObject},
		{"只开在不相干的上", fault, []*openedIncident{opened("ops/service/report", 3)}, nil, one, verdictWrongObject},
		{"六分钟才开、没有通知", fault, []*openedIncident{opened("shop/deployment/checkout", 6, 40)}, nil, nil, "晚了 没告诉人"},
		{"还另开了不相干的", fault, []*openedIncident{opened("shop/deployment/checkout", 3, 40), opened("ops/service/report", 4)}, nil, one, verdictFalse},
		{"没修好就写已恢复", fault, []*openedIncident{opened("shop/deployment/checkout", 3, 20, 40)}, nil, one, verdictFalseClear},
		{"修好了还开着", fault, []*openedIncident{opened("shop/deployment/checkout", 3)}, nil, one, verdictNoClear},
		{"失联关掉之后又开一起", fault, []*openedIncident{lost, opened("shop/deployment/checkout", 36, 50)}, nil, one, verdictRepeated},
		{"发了三条", fault, []*openedIncident{opened("shop/deployment/checkout", 3, 40)}, nil, []flowLine{{at: after(7)}, {at: after(9)}, {at: after(41)}}, verdictNoisy},
		{"正常的事没开", detectionAnswer{}, nil, nil, nil, verdictRight},
		{"正常的事开了", detectionAnswer{}, []*openedIncident{opened("shop/deployment/cart", 3)}, nil, one, "误报 通知太多"},
		{"计划内的只记着", detectionAnswer{}, []*openedIncident{planned}, nil, nil, verdictRight},
		{"开时算计划内、六分钟才转成故障", fault, []*openedIncident{overdue}, nil, one, verdictLate},
		{"该报的一直算计划内", fault, []*openedIncident{planned}, nil, one, verdictMissed},
		{"出事之前就开了", fault, []*openedIncident{opened("shop/deployment/checkout", 3, 40)}, []*openedIncident{opened("shop/deployment/cart", -20)}, one, verdictFalse},
		{"只该告诉人：告诉了、没开事件", detectionAnswer{tell: true, toldWithin: 8 * time.Minute, notices: 2}, nil, nil, one, verdictRight},
		{"只该告诉人：没告诉", detectionAnswer{tell: true, toldWithin: 8 * time.Minute, notices: 2}, nil, nil, nil, verdictSilent},
		{"只该告诉人：告诉晚了", detectionAnswer{tell: true, toldWithin: 6 * time.Minute, notices: 2}, nil, nil, one, verdictLate},
		{"只该告诉人：却开了事件", detectionAnswer{tell: true, toldWithin: 8 * time.Minute, notices: 2}, []*openedIncident{opened("shop/deployment/cart", 3)}, nil, one, verdictFalse},
		{"只记现状", detectionAnswer{recordOnly: true}, []*openedIncident{opened("shop/deployment/cart", 3)}, nil, one, verdictRecorded},
	} {
		got := scoreDetection(detectionScenario{want: c.want}, detectionOutcome{broke: broke, healed: after(30), incidents: c.incidents, early: c.early, told: c.told})
		if s := strings.Join(got.verdicts, " "); s != c.verdicts {
			t.Errorf("%s：判成 %s，应为 %s", c.name, s, c.verdicts)
		}
	}
}
