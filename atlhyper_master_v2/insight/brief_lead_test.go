package insight

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
)

// leadSource 简报的数据：开始最早的是组员 inc-m，简报说的是源头 inc-root；详情与调查按事件号各给各的
type leadSource struct {
	briefSourceStub
	ov      *model.IncidentsOverview
	details map[string]*aiops.IncidentDetail
	invs    map[string]*model.IncidentInvestigation
	asked   *[]string
}

func (s leadSource) GetIncidentsOverview(context.Context, string, *time.Location, time.Time) (*model.IncidentsOverview, error) {
	return s.ov, nil
}
func (s leadSource) GetAIOpsIncidentDetail(_ context.Context, id string) (*aiops.IncidentDetail, error) {
	*s.asked = append(*s.asked, "detail:"+id)
	return s.details[id], nil
}
func (s leadSource) GetIncidentInvestigation(_ context.Context, id string, _ func(string) bool) (*model.IncidentInvestigation, error) {
	*s.asked = append(*s.asked, "inv:"+id)
	return s.invs[id], nil
}

func doneInvestigation(statement string) *model.IncidentInvestigation {
	return &model.IncidentInvestigation{Status: model.InvestigationDone, Structured: true,
		Findings: model.InvestigationFindings{RootCause: model.InvestigationRoot{Statement: statement}}}
}

// 开始最早的一起归在源头下：标题说源头与归到它下面的几起，右边的链（incidentId）与调查结论都取源头的
func TestBrief_LeadIsRoot(t *testing.T) {
	asked := []string{}
	src := leadSource{
		ov: &model.IncidentsOverview{Active: 2,
			ActiveFirst: &model.IncidentRefSummary{ID: "inc-m", SubjectName: "checkout", Severity: "medium"},
			ActiveLead:  &model.ActiveLead{ID: "inc-root", SubjectName: "node-a", Severity: "high", Via: model.ActiveLeadViaRoot, Impacted: 5, ImpactedActive: 3}},
		details: map[string]*aiops.IncidentDetail{
			"inc-root": {Incident: aiops.Incident{ID: "inc-root", StartedAt: briefNow.Add(-20 * time.Minute), RootCause: "_cluster/node/node-a"}},
			"inc-m":    {Incident: aiops.Incident{ID: "inc-m", StartedAt: briefNow.Add(-21 * time.Minute), RootCause: "shop/pod/checkout-1"}},
		},
		invs:  map[string]*model.IncidentInvestigation{"inc-root": doneInvestigation("node-a 断电")},
		asked: &asked,
	}
	b, err := NewBriefer(src).Brief(context.Background(), "c1", briefNow, true)
	if err != nil || b.IncidentID == nil || *b.IncidentID != "inc-root" {
		t.Fatalf("说源头那一起：%+v %v", b, err)
	}
	if b.Title.Code != CodeBriefIncidentGroup || b.Title.Params["root"] != "node-a" || b.Title.Params["impacted"] != 5 {
		t.Errorf("标题说源头与受影响几起：%+v", b.Title)
	}
	if b.Tone != model.ToneCrit || b.Since == nil || *b.Since != "2026-11-30T05:12:00Z" {
		t.Errorf("色调与起点按源头：%s %v", b.Tone, b.Since)
	}
	last := b.Body[len(b.Body)-1]
	if last.Code != CodeBriefIncidentInvestigation || last.Params["statement"] != "node-a 断电" {
		t.Errorf("调查结论取源头的：%+v", b.Body)
	}
	for _, a := range asked {
		if a == "detail:inc-m" || a == "inv:inc-m" {
			t.Errorf("不再读组员的详情与调查：%v", asked)
		}
	}
}

// 说的这一起是同组代表：标题说另外几起同时出问题
func TestBrief_LeadIsCoGroupRepresentative(t *testing.T) {
	ov := &model.IncidentsOverview{Active: 1, ActiveFirst: &model.IncidentRefSummary{ID: "inc-m", SubjectName: "checkout", Severity: "medium"},
		ActiveLead: &model.ActiveLead{ID: "inc-rep", SubjectName: "gateway", Severity: "medium", Via: model.ActiveLeadViaCoGroup, CoGroupOthers: 3}}
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-rep", StartedAt: briefNow.Add(-5 * time.Minute), RootCause: "shop/service/gateway"}}
	b := briefOf(ov, detail, nil, nil, &model.OverviewSignals{}, nil, briefNow)
	if *b.IncidentID != "inc-rep" || b.Title.Code != CodeBriefIncidentCoGroup || b.Title.Params["subject"] != "gateway" || b.Title.Params["others"] != 3 || b.Tone != model.ToneWarn {
		t.Errorf("代表：%+v %s", b.Title, b.Tone)
	}
}

// 对照：没有归并、没有同组时与原来一样（主证据 / 源头 / 只说主体）
func TestBrief_LeadWithoutLinksUnchanged(t *testing.T) {
	ov := &model.IncidentsOverview{Active: 1, ActiveFirst: &model.IncidentRefSummary{ID: "inc-1", SubjectName: "checkout", Severity: "high"},
		ActiveLead: &model.ActiveLead{ID: "inc-1", SubjectName: "checkout", Severity: "high", Via: model.ActiveLeadViaSelf}}
	detail := &aiops.IncidentDetail{Incident: aiops.Incident{StartedAt: briefNow.Add(-time.Minute), RootCause: "data/pod/inventory-db-0"}}
	if b := briefOf(ov, detail, nil, nil, &model.OverviewSignals{}, nil, briefNow); b.Title.Code != CodeBriefIncidentRoot || *b.IncidentID != "inc-1" {
		t.Errorf("没有关联照旧：%+v", b.Title)
	}
	// 受影响的几起都是 0、同组只有它自己：不说「另有」
	ov.ActiveLead.Impacted, ov.ActiveLead.CoGroupOthers = 0, 0
	if b := briefOf(ov, nil, nil, nil, &model.OverviewSignals{}, nil, briefNow); b.Title.Code != CodeBriefIncidentPlain {
		t.Errorf("没有详情只说主体：%+v", b.Title)
	}
}
