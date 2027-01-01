package chain

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 源头那一行的起止就是事件记下的（列表、标题、通知说的同一份），曲线只用来分出中间好没好过；复发过的一段一段照记下的
func TestSpread_OwnRowSaysTheRecordedTimes(t *testing.T) {
	minute := func(m int) time.Time { return spreadStart.Add(time.Duration(m) * time.Minute) }
	bad := []float64{420, 1170, 980, 45, 45, 45, 45, 900, 640}
	incident := func(over func(d *aiops.IncidentDetail)) *aiops.IncidentDetail {
		d := &aiops.IncidentDetail{Incident: aiops.Incident{TimesReal: true, State: aiops.StateRecovery, StartedAt: minute(-1), CreatedAt: minute(3), DurationS: 11 * 60, SubjectName: "user", SubjectType: "service", What: &aiops.IncidentWhat{Kind: aiops.WhatSlow}}}
		over(d)
		return d
	}
	first, second := minute(4), minute(10)
	for _, c := range []struct {
		name   string
		detail *aiops.IncidentDetail
		want   [][2]string // 止为空 = 还没好
	}{
		{"中间好过四分钟", incident(func(*aiops.IncidentDetail) {}), [][2]string{{at(-1), at(3)}, {at(7), at(10)}}},
		{"还没好", incident(func(d *aiops.IncidentDetail) { d.State = aiops.StateIncident }), [][2]string{{at(-1), at(3)}, {at(7), ""}}},
		{"恢复过又坏的，照记下的两段", incident(func(d *aiops.IncidentDetail) {
			d.Episodes, d.RoundFirstEpisode = 2, 1
			d.Segments = []aiops.IncidentSegment{{StartedAt: minute(-1), EndedAt: &first}, {StartedAt: minute(6), EndedAt: &second}}
		}), [][2]string{{at(-1), at(4)}, {at(6), at(10)}}},
	} {
		lane := spreadChain(40, serviceLane("user", model.ChainRoleRoot, model.ChainHealthProblem, curve(40, 45, 8, bad...)))
		WithSpread(lane, c.detail, SpreadFacts{Now: spreadStart.Add(time.Hour)})
		row := lane.Spread.Rows[0]
		var got [][2]string
		for _, b := range row.Bad {
			end := ""
			if b.To != nil {
				end = *b.To
			}
			got = append(got, [2]string{b.From, end})
		}
		if len(got) != len(c.want) {
			t.Fatalf("%s：%v，应为 %v", c.name, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("%s 第 %d 段：%v，应为 %v", c.name, i+1, got[i], c.want[i])
			}
		}
	}
}

// 慢的只是一个接口：整个服务的曲线看不出来，画起止、不画曲线，也不拿那个接口平时的数当整个服务的平时
func TestSpread_OnlyOneEndpointSlow(t *testing.T) {
	usual := 1700.0
	what := &aiops.IncidentWhat{Kind: aiops.WhatSlow, Signal: aiops.SignalAPMLatency, OnlyOperation: true, Operation: &aiops.WorseOperation{Name: "POST /login", Now: 3600, Usual: &usual},
		Number: &aiops.WhatNumber{Unit: aiops.UsualMs, Usual: &usual, Bound: aiops.UsualMost}}
	build := func(only bool) *model.IncidentChain {
		w := *what
		w.OnlyOperation = only
		c := spreadChain(40, serviceLane("user", model.ChainRoleRoot, model.ChainHealthProblem, curve(40, 45, 8, 420, 1170, 980, 45, 45, 45, 45, 900, 640)))
		WithSpread(c, &aiops.IncidentDetail{Incident: aiops.Incident{TimesReal: true, State: aiops.StateIncident, StartedAt: spreadStart, CreatedAt: spreadStart, SubjectName: "user", SubjectType: "service", What: &w}}, SpreadFacts{Now: spreadStart.Add(time.Hour)})
		return c
	}
	if row := build(true).Spread.Rows[0]; row.Shape != model.SpreadBand || row.Metric != nil || row.Usual != nil {
		t.Errorf("只有一个接口慢：%+v", row)
	}
	if row := build(false).Spread.Rows[0]; row.Metric == nil {
		t.Errorf("整个服务慢的照旧画曲线：%+v", row)
	}
}
