package chain

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 牵连进来的那一起坏过两次：中间好着的时间不画成坏的，一段一段照它自己记下的；有曲线的，各段之内再按曲线分。
// 时间轴之前就好了的那几段不画；读不到各段的照旧画成一整段
func TestSpread_LinkedIncidentBadTwice(t *testing.T) {
	minute := func(m int) time.Time { return spreadStart.Add(time.Duration(m) * time.Minute) }
	segment := func(from, to int) aiops.IncidentSegment {
		end := minute(to)
		return aiops.IncidentSegment{StartedAt: minute(from), EndedAt: &end}
	}
	still := aiops.IncidentSegment{StartedAt: minute(20)}
	ended := minute(24)
	band := func() model.ChainLane {
		return model.ChainLane{Key: "lane-gateway", Type: "service", Entity: model.ChainEntity{Key: "shop/service/gateway", Kind: "service", Name: "gateway"}, Health: model.ChainHealthProblem}
	}
	drawn := func(values []*float64) model.ChainLane {
		return serviceLane("gateway", "", model.ChainHealthProblem, values)
	}
	for _, c := range []struct {
		name     string
		lane     model.ChainLane
		role     string
		segments []aiops.IncidentSegment
		ended    *time.Time
		want     [][2]string // 止为空 = 还没好
	}{
		{"没有曲线", band(), model.ChainRoleImpacted, []aiops.IncidentSegment{segment(1, 4), segment(20, 24)}, &ended, [][2]string{{at(1), at(4)}, {at(20), at(24)}}},
		{"源头那一起", band(), model.ChainRoleLinkedRoot, []aiops.IncidentSegment{segment(1, 4), segment(20, 24)}, &ended, [][2]string{{at(1), at(4)}, {at(20), at(24)}}},
		{"第二次还没好", band(), model.ChainRoleImpacted, []aiops.IncidentSegment{segment(1, 4), still}, nil, [][2]string{{at(1), at(4)}, {at(20), ""}}},
		{"时间轴之前好了的", band(), model.ChainRoleImpacted, []aiops.IncidentSegment{segment(-300, -290), segment(1, 4), segment(20, 24)}, &ended, [][2]string{{at(1), at(4)}, {at(20), at(24)}}},
		{"有曲线，第一段中间好过", drawn(curve(40, 45, 9, 900, 45, 45, 45, 900)), model.ChainRoleImpacted, []aiops.IncidentSegment{segment(1, 6), segment(20, 24)}, &ended,
			[][2]string{{at(1), at(2)}, {at(5), at(6)}, {at(20), at(24)}}},
		{"读不到各段", band(), model.ChainRoleImpacted, nil, &ended, [][2]string{{at(1), at(24)}}},
	} {
		c.lane.Role, c.lane.Linked = c.role, &model.ChainLinked{IncidentID: "inc-gateway"}
		ref := aiops.IncidentLinkRef{IncidentID: "inc-gateway", StartedAt: minute(1), EndedAt: c.ended, Recurrence: 1, RootCause: "shop/service/gateway"}
		detail := &aiops.IncidentDetail{Incident: aiops.Incident{TimesReal: true, State: aiops.StateIncident, StartedAt: minute(0), CreatedAt: minute(2), SubjectName: "user", SubjectType: "service", What: &aiops.IncidentWhat{Kind: aiops.WhatSlow}}}
		if c.role == model.ChainRoleLinkedRoot {
			detail.Root = &ref
		} else {
			detail.Impacted = []aiops.IncidentLinkRef{ref}
		}
		read := func(_ context.Context, id string) ([]aiops.IncidentSegment, error) {
			if c.segments == nil {
				return nil, errors.New("读不到")
			}
			return c.segments, nil
		}
		chain := spreadChain(40, serviceLane("user", model.ChainRoleLocalRoot, model.ChainHealthProblem, curve(40, 45, 8, slices.Repeat([]float64{900}, 30)...)), c.lane)
		WithSpread(chain, WithLinkedSegments(context.Background(), detail, read), SpreadFacts{Now: minute(30)})
		i := slices.IndexFunc(chain.Spread.Rows, func(r model.SpreadRow) bool { return r.IncidentID == "inc-gateway" })
		if i < 0 {
			t.Fatalf("%s：没有这一行 %+v", c.name, chain.Spread.Rows)
		}
		var got [][2]string
		for _, b := range chain.Spread.Rows[i].Bad {
			end := ""
			if b.To != nil {
				end = *b.To
			}
			got = append(got, [2]string{b.From, end})
		}
		if row := chain.Spread.Rows[i]; !slices.Equal(got, c.want) || row.From != c.want[0][0] || (row.To == nil) != (c.want[len(c.want)-1][1] == "") {
			t.Errorf("%s：%v（%s 起），应为 %v", c.name, got, row.From, c.want)
		}
	}
}

// 只坏过一次的不去读；不改传入的
func TestWithLinkedSegments_OnlyForThoseBadAgain(t *testing.T) {
	d := &aiops.IncidentDetail{}
	d.Root = &aiops.IncidentLinkRef{IncidentID: "once"}
	d.Impacted = []aiops.IncidentLinkRef{{IncidentID: "again", Recurrence: 1}, {IncidentID: "once-too"}}
	var asked []string
	out := WithLinkedSegments(context.Background(), d, func(_ context.Context, id string) ([]aiops.IncidentSegment, error) {
		asked = append(asked, id)
		return []aiops.IncidentSegment{{}, {}}, nil
	})
	if !slices.Equal(asked, []string{"again"}) || len(out.Impacted[0].Segments) != 2 || d.Impacted[0].Segments != nil {
		t.Errorf("问了 %v，%+v", asked, out.Impacted)
	}
}
