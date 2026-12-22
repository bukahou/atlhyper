package aiops

import "testing"

// 组员页顶上那一行：这一起归到了哪个源头下（曾经归到过的都算），按两起现在的状态给说法码
func TestRootNoteOf(t *testing.T) {
	root := func(state EntityState) *IncidentLinkRef {
		return &IncidentLinkRef{IncidentID: "inc-root", SubjectName: "node-a", State: state}
	}
	for _, c := range []struct {
		name       string
		self, root EntityState
		code       string
	}{
		{"两起都还在进行", StateIncident, StateWarning, RootNoteUnder},
		{"源头已恢复、这一起还在进行", StateWarning, StateRecovery, RootNoteRootRecovered},
		{"这一起已恢复（关联已解除）", StateRecovery, StateIncident, RootNoteWasUnder},
		{"两起都已关闭", StateStable, StateStable, RootNoteWasUnder},
	} {
		d := &IncidentDetail{Incident: Incident{ID: "inc-m", State: c.self, RootIncidentID: "inc-root", Root: root(c.root)}}
		n := RootNoteOf(d)
		if n == nil || n.Code != c.code || n.RootIncidentID != "inc-root" || n.RootSubjectName != "node-a" {
			t.Errorf("%s：%+v", c.name, n)
		}
	}
	// 对照：没有归到过源头下（含源头自己）没有这一行
	if n := RootNoteOf(&IncidentDetail{Incident: Incident{ID: "inc-root", State: StateIncident, LinkedCount: 3}}); n != nil {
		t.Errorf("源头自己 / 没有关联：%+v", n)
	}
}
