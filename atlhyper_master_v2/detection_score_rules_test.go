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
		{"只该告诉人：告诉晚了", detectionAnswer{tell: true, toldWithin: 6 * time.Minute, notices: 2}, nil, nil, one, verdictToldLate},
		{"只该告诉人：却开了事件", detectionAnswer{tell: true, toldWithin: 8 * time.Minute, notices: 2}, []*openedIncident{opened("shop/deployment/cart", 3)}, nil, one, verdictFalse},
		{"开得及时、告诉得晚", detectionAnswer{on: fault.on, within: 5 * time.Minute, tell: true, toldWithin: 6 * time.Minute, notices: 2}, []*openedIncident{opened("shop/deployment/checkout", 3)}, nil, one, verdictToldLate},
		{"隔几个小时又坏的，开两起都行", detectionAnswer{on: fault.on, within: 5 * time.Minute, notices: 2, mayRepeat: true}, []*openedIncident{opened("shop/deployment/checkout", 3, 40), opened("shop/deployment/checkout", 300, 340)}, nil, one, verdictRight},
		{"只记现状", detectionAnswer{recordOnly: true}, []*openedIncident{opened("shop/deployment/cart", 3)}, nil, one, verdictRecorded},
	} {
		got := scoreDetection(detectionScenario{want: c.want}, detectionOutcome{broke: broke, healed: after(30), incidents: c.incidents, early: c.early, told: c.told})
		if s := strings.Join(got.verdicts, " "); s != c.verdicts {
			t.Errorf("%s：判成 %s，应为 %s", c.name, s, c.verdicts)
		}
	}
}

// 归组、另一件不相干的事、先告诉人的是谁、中间好过的几段
func TestScoreDetection_Together(t *testing.T) {
	broke := time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)
	after := func(m int) time.Time { return broke.Add(time.Duration(m) * time.Minute) }
	opened := func(id, subject string, m int, under string, recovered ...int) *openedIncident {
		inc := &openedIncident{id: id, subject: subject, severity: "high", at: after(m), under: under}
		for _, r := range recovered {
			inc.recovered = append(inc.recovered, after(r))
		}
		return inc
	}
	says := func(m int, text string) flowLine { return flowLine{at: after(m), detail: text} }
	chain := detectionAnswer{on: []string{"_cluster/node/node-2"}, also: []string{"shop/service/cart"}, within: 5 * time.Minute, tell: true, toldWithin: 5 * time.Minute, notices: 3, whole: true, firstSays: "node-2"}
	two := detectionAnswer{on: []string{"shop/deployment/cart"}, within: 5 * time.Minute, tell: true, notices: 4,
		second: &secondFault{on: []string{"shop/deployment/orders"}, says: "orders", within: 5 * time.Minute, toldWithin: 8 * time.Minute}}
	flapping := detectionAnswer{on: []string{"shop/deployment/cart"}, within: 5 * time.Minute, notices: 4, recovers: true}
	node, cart, orders := opened("1", "_cluster/node/node-2", 2, ""), opened("2", "shop/service/cart@prod", 3, "1"), opened("3", "shop/deployment/orders", 4, "")
	for _, c := range []struct {
		name      string
		want      detectionAnswer
		incidents []*openedIncident
		parties   map[string]string
		second    time.Time
		calm      []flowSpan
		told      []flowLine
		verdicts  string
	}{
		{"归到源头下面", chain, []*openedIncident{node, cart}, map[string]string{"1": "1", "2": "1"}, time.Time{}, nil, []flowLine{says(4, "node-2 失联")}, verdictRight},
		{"各是各的", chain, []*openedIncident{node, cart}, map[string]string{"1": "1", "2": "2"}, time.Time{}, nil, []flowLine{says(4, "node-2 失联")}, verdictSplit},
		{"源头反了", chain, []*openedIncident{opened("1", "_cluster/node/node-2", 2, "2"), opened("2", "shop/service/cart", 3, "")}, map[string]string{"1": "1", "2": "1"}, time.Time{}, nil, []flowLine{says(4, "node-2 失联")}, verdictWrongRoot},
		{"先说了跟着坏的", chain, []*openedIncident{node, cart}, map[string]string{"1": "1", "2": "1"}, time.Time{}, nil, []flowLine{says(4, "cart 打不开"), says(5, "node-2 失联")}, verdictWrongFirst},
		{"两件各算各的", two, []*openedIncident{opened("2", "shop/deployment/cart", 3, ""), orders}, map[string]string{"2": "2", "3": "3"}, time.Time{}, nil, []flowLine{says(4, "cart"), says(6, "orders")}, verdictRight},
		{"两件混成一起", two, []*openedIncident{opened("2", "shop/deployment/cart", 3, "3"), orders}, map[string]string{"2": "2", "3": "2"}, time.Time{}, nil, []flowLine{says(4, "cart"), says(6, "orders")}, verdictMerged},
		{"跟着坏的那个两边都沾，两件本身没混", two, []*openedIncident{opened("2", "shop/deployment/cart", 3, ""), orders}, map[string]string{"2": "2", "3": "2"}, time.Time{}, nil, []flowLine{says(4, "cart"), says(6, "orders")}, verdictRight},
		{"另一件没开也没说", two, []*openedIncident{opened("2", "shop/deployment/cart", 3, "")}, map[string]string{"2": "2"}, time.Time{}, nil, []flowLine{says(4, "cart")}, "另一件漏报 另一件没告诉人"},
		{"另一件后来才出，从它自己算起", two, []*openedIncident{opened("2", "shop/deployment/cart", 3, ""), opened("3", "shop/deployment/orders", 24, "")}, map[string]string{"2": "2", "3": "3"}, after(20), nil,
			[]flowLine{says(4, "cart"), says(30, "orders")}, "另一件告诉得晚"},
		{"中间好过的那一段里写已恢复不算错", flapping, []*openedIncident{opened("2", "shop/deployment/cart", 3, "", 12, 40)}, map[string]string{"2": "2"}, time.Time{}, []flowSpan{{after(10), after(13)}}, nil, verdictRight},
		{"只在中间好过的那一段里写过已恢复、之后没再坏，算好了", flapping, []*openedIncident{opened("2", "shop/deployment/cart", 3, "", 12)}, map[string]string{"2": "2"}, time.Time{}, []flowSpan{{after(10), after(13)}}, nil, verdictRight},
		{"又坏了的时候写已恢复算错", flapping, []*openedIncident{opened("2", "shop/deployment/cart", 3, "", 14, 40)}, map[string]string{"2": "2"}, time.Time{}, []flowSpan{{after(10), after(13)}}, nil, verdictFalseClear},
	} {
		got := scoreDetection(detectionScenario{want: c.want}, detectionOutcome{broke: broke, healed: after(30), second: c.second, calm: c.calm, incidents: c.incidents, parties: c.parties, told: c.told})
		if s := strings.Join(got.verdicts, " "); s != c.verdicts {
			t.Errorf("%s：判成 %s，应为 %s", c.name, s, c.verdicts)
		}
	}
}
