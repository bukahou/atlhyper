package incidents

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

func leadOverview(active []*aiops.Incident) *model.IncidentsOverview {
	week := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return incidentsOverview(nil, nil, active, nil, nil, week, time.UTC)
}

var leadStart = time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)

// 开始最早的一起归在还在进行的源头下：简报说源头（库里的关联与进行中清单差一轮时，组员会出现在清单里）
func TestOverviewLead_MemberResolvesToRoot(t *testing.T) {
	root := &aiops.Incident{ID: "inc-root", SubjectName: "node-a", Severity: "high", State: aiops.StateIncident, StartedAt: leadStart.Add(time.Minute),
		LinkedCount: 3, Impacted: []aiops.IncidentLinkRef{
			{IncidentID: "inc-m1", State: aiops.StateIncident}, {IncidentID: "inc-m2", State: aiops.StateWarning}, {IncidentID: "inc-m3", State: aiops.StateRecovery},
		}}
	member := &aiops.Incident{ID: "inc-m1", SubjectName: "checkout", Severity: "medium", State: aiops.StateIncident, StartedAt: leadStart,
		RootIncidentID: "inc-root", Root: &aiops.IncidentLinkRef{IncidentID: "inc-root", SubjectName: "node-a", Severity: "high", State: aiops.StateIncident}}
	o := leadOverview([]*aiops.Incident{root, member})
	if o.ActiveFirst == nil || o.ActiveFirst.ID != "inc-m1" {
		t.Fatalf("activeFirst 照旧是开始最早的：%+v", o.ActiveFirst)
	}
	want := model.ActiveLead{ID: "inc-root", SubjectName: "node-a", Severity: "high", Via: model.ActiveLeadViaRoot, Impacted: 3, ImpactedActive: 2}
	if o.ActiveLead == nil || *o.ActiveLead != want {
		t.Errorf("组员取到源头：%+v", o.ActiveLead)
	}
}

// 源头已经恢复（不在进行中）：简报仍说这一起自己（「现在」的源头才改说）
func TestOverviewLead_RecoveredRootKeepsSelf(t *testing.T) {
	member := &aiops.Incident{ID: "inc-m1", SubjectName: "checkout", Severity: "medium", State: aiops.StateIncident, StartedAt: leadStart,
		RootIncidentID: "inc-root", Root: &aiops.IncidentLinkRef{IncidentID: "inc-root", SubjectName: "node-a", Severity: "high", State: aiops.StateRecovery}}
	o := leadOverview([]*aiops.Incident{member})
	want := model.ActiveLead{ID: "inc-m1", SubjectName: "checkout", Severity: "medium", Via: model.ActiveLeadViaSelf}
	if o.ActiveLead == nil || *o.ActiveLead != want {
		t.Errorf("源头已恢复时取自己：%+v", o.ActiveLead)
	}
}

// 开始最早的一起是同组的组员、代表还在进行：简报说代表，带上组里另外几起
func TestOverviewLead_MemberResolvesToCoGroupRepresentative(t *testing.T) {
	rep := &aiops.Incident{ID: "inc-rep", SubjectName: "gateway", Severity: "high", State: aiops.StateIncident, StartedAt: leadStart.Add(30 * time.Second),
		CoGroup: &aiops.IncidentCoGroup{ID: "inc-rep", Representative: true, Size: 4}}
	member := &aiops.Incident{ID: "inc-m", SubjectName: "checkout", Severity: "medium", State: aiops.StateWarning, StartedAt: leadStart,
		CoGroup: &aiops.IncidentCoGroup{ID: "inc-rep", Size: 4}}
	o := leadOverview([]*aiops.Incident{rep, member})
	want := model.ActiveLead{ID: "inc-rep", SubjectName: "gateway", Severity: "high", Via: model.ActiveLeadViaCoGroup, CoGroupOthers: 3}
	if o.ActiveLead == nil || *o.ActiveLead != want {
		t.Errorf("组员取到代表：%+v", o.ActiveLead)
	}
}

// 开始最早的一起自己就是源头：取自己，带上归到它下面的几起
func TestOverviewLead_RootItself(t *testing.T) {
	root := &aiops.Incident{ID: "inc-root", SubjectName: "node-a", Severity: "critical", State: aiops.StateIncident, StartedAt: leadStart,
		LinkedCount: 2, Impacted: []aiops.IncidentLinkRef{{IncidentID: "inc-m1", State: aiops.StateIncident}, {IncidentID: "inc-m2", State: aiops.StateStable}}}
	o := leadOverview([]*aiops.Incident{root})
	want := model.ActiveLead{ID: "inc-root", SubjectName: "node-a", Severity: "critical", Via: model.ActiveLeadViaSelf, Impacted: 2, ImpactedActive: 1}
	if o.ActiveLead == nil || *o.ActiveLead != want {
		t.Errorf("源头自己：%+v", o.ActiveLead)
	}
}

// 对照：没有任何关联时 lead = activeFirst；没有进行中的为 nil
func TestOverviewLead_NoLinksIsSelf(t *testing.T) {
	a := &aiops.Incident{ID: "inc-a", SubjectName: "checkout", Severity: "low", State: aiops.StateWarning, StartedAt: leadStart}
	b := &aiops.Incident{ID: "inc-b", SubjectName: "gateway", Severity: "high", State: aiops.StateIncident, StartedAt: leadStart.Add(time.Hour)}
	o := leadOverview([]*aiops.Incident{b, a})
	want := model.ActiveLead{ID: "inc-a", SubjectName: "checkout", Severity: "low", Via: model.ActiveLeadViaSelf}
	if o.ActiveLead == nil || *o.ActiveLead != want || o.ActiveFirst.ID != "inc-a" {
		t.Errorf("没有关联取自己：%+v", o.ActiveLead)
	}
	if empty := leadOverview(nil); empty.ActiveLead != nil || empty.ActiveFirst != nil {
		t.Errorf("没有进行中的：%+v", empty.ActiveLead)
	}
}
