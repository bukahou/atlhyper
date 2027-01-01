package insight

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// activeSource 有几起在进行、各有结论的集群
type activeSource struct {
	briefSourceStub
	first  string
	rows   []*aiops.Incident
	causes map[string]*model.IncidentCause
	inv    *model.IncidentInvestigation
	detail aiops.IncidentDetail
}

func (s activeSource) GetIncidentsOverview(context.Context, string, *time.Location, time.Time) (*model.IncidentsOverview, error) {
	return &model.IncidentsOverview{Active: len(s.rows), ActiveLead: &model.ActiveLead{ID: s.first, SubjectName: s.first, Severity: "medium"}}, nil
}
func (s activeSource) GetAIOpsIncidents(_ context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	if opts.Phase != aiops.PhaseActive || !opts.Grouped || opts.Expected != aiops.ExpectedExclude {
		return nil, 0, nil
	}
	return s.rows, len(s.rows), nil
}
func (s activeSource) GetIncidentCauses(context.Context, string, []string) (map[string]*model.IncidentCause, error) {
	return s.causes, nil
}
func (s activeSource) GetAIOpsIncidentDetail(_ context.Context, id string) (*aiops.IncidentDetail, error) {
	d := s.detail
	d.ID, d.StartedAt = id, briefNow.Add(-9*time.Minute)
	return &d, nil
}
func (s activeSource) GetIncidentInvestigation(context.Context, string, func(string) bool) (*model.IncidentInvestigation, error) {
	return s.inv, nil
}

func going(id, sev string, minutesAgo int, clearing bool) *aiops.Incident {
	x := &aiops.Incident{ID: id, SubjectName: id, Severity: sev, StartedAt: briefNow.Add(-time.Duration(minutesAgo) * time.Minute)}
	if clearing {
		x.Clearing = &aiops.IncidentClearing{}
	}
	return x
}

func briefFor(t *testing.T, s activeSource, access bool) *model.OverviewBrief {
	t.Helper()
	b, err := NewBriefer(s).Brief(context.Background(), "c", briefNow, access)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// 几件一起时先说最要紧的：更重的、还坏着的；同样重的仍是开始最早的
func TestBrief_LeadIsMostUrgent(t *testing.T) {
	cases := []struct {
		name string
		rows []*aiops.Incident
		lead string
		rest []string
	}{
		{"一样重取最早的", []*aiops.Incident{going("late", "medium", 3, false), going("first", "medium", 20, false)}, "first", []string{"late"}},
		{"更重的先说", []*aiops.Incident{going("first", "medium", 20, false), going("heavy", "critical", 3, false), going("mid", "high", 9, false)}, "heavy", []string{"mid", "first"}},
		{"正在好转的让给还坏着的", []*aiops.Incident{going("first", "high", 20, true), going("still", "medium", 3, false)}, "still", []string{"first"}},
		{"列表里没有这一起", nil, "first", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := activeSource{first: "first", rows: c.rows}
			if c.rows == nil {
				s.rows = []*aiops.Incident{}
			}
			ov := &model.IncidentsOverview{Active: 1, ActiveLead: &model.ActiveLead{ID: "first"}}
			_, st := NewBriefer(s).incidentStory(context.Background(), "c", ov, briefNow, true, func(p string, err error) { t.Errorf("%s: %v", p, err) })
			if st.lead == nil || st.lead.Incident.ID != c.lead {
				t.Fatalf("说的是 %+v，要 %s", st.lead, c.lead)
			}
			var rest []string
			for _, r := range st.others {
				rest = append(rest, r.ID)
			}
			if !slices.Equal(rest, c.rest) {
				t.Errorf("另外几起 %v，要 %v", rest, c.rest)
			}
		})
	}
}

func TestBrief_OthersCapped(t *testing.T) {
	s := activeSource{first: "a", rows: []*aiops.Incident{going("a", "high", 9, false)}}
	for _, id := range []string{"b", "c", "d", "e", "f", "g"} {
		s.rows = append(s.rows, going(id, "low", 5, false))
	}
	if b := briefFor(t, s, true); len(b.Others) != briefOthers || b.OthersMore != 2 {
		t.Errorf("列了 %d 起，另有 %d 起", len(b.Others), b.OthersMore)
	}
}

// 没有权限看调查：查到哪一步照给，原因、建议的文字不给；上一轮的结论写明是哪一次的
func TestBrief_LeadCauseAndAdvice(t *testing.T) {
	old := briefNow.Add(-24 * time.Hour).Format(time.RFC3339)
	s := activeSource{first: "a", rows: []*aiops.Incident{going("a", "high", 9, false)},
		causes: map[string]*model.IncidentCause{"a": {State: model.InvestigationStateFound, Statement: "测试接口一调就崩"}},
		detail: aiops.IncidentDetail{Incident: aiops.Incident{Recurrence: 1}},
		inv:    &model.IncidentInvestigation{Status: model.InvestigationDone, Structured: true, StartedAt: old, Proposals: []model.InvestigationProposal{{Title: "关掉测试接口"}, {Title: "加鉴权"}}}}
	b := briefFor(t, s, true)
	if b.Lead.Incident.Cause.Statement != "测试接口一调就崩" || b.Lead.Advice != "关掉测试接口" {
		t.Errorf("有权限：%+v %q", b.Lead.Incident.Cause, b.Lead.Advice)
	}
	if want := s.detail.BeforeRound(briefNow.Add(-24 * time.Hour)); (b.Lead.EarlierAt != nil) != want {
		t.Errorf("上一轮的结论：%v，要 %v", b.Lead.EarlierAt, want)
	}
	if b := briefFor(t, s, false); b.Lead.Incident.Cause.State != model.InvestigationStateFound || b.Lead.Incident.Cause.Statement != "" || b.Lead.Advice != "" || b.Lead.EarlierAt != nil {
		t.Errorf("没权限也给了文字：%+v %+v", b.Lead, b.Lead.Incident.Cause)
	}
}
