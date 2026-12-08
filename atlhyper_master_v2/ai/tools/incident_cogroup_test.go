package tools

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// 查事件的两个工具带上同一时刻一起出问题的组：组编号（= 代表）、是不是代表、组里几起；不在组里不带
func TestIncidentRow_CoGroup(t *testing.T) {
	members := []aiops.IncidentLinkRef{{IncidentID: "inc-a", Subject: "_cluster/host/a.example.com"}, {IncidentID: "inc-b", Subject: "_cluster/host/b.example.com"},
		{IncidentID: "inc-c", Subject: "_cluster/host/c.example.com"}}
	rep := &aiops.Incident{ID: "inc-a", CoGroup: &aiops.IncidentCoGroup{ID: "inc-a", Representative: true, Size: 3, WindowSeconds: 120}}
	got, ok := incidentRow(rep)["coGroup"].(map[string]any)
	if !ok || got["id"] != "inc-a" || got["representative"] != true || got["size"] != 3 {
		t.Errorf("代表：%v", got)
	}
	member := &aiops.Incident{ID: "inc-b", CoGroup: &aiops.IncidentCoGroup{ID: "inc-a", Size: 3, WindowSeconds: 120, Members: members}}
	got, ok = incidentRow(member)["coGroup"].(map[string]any)
	if !ok || got["id"] != "inc-a" || got["representative"] != false || got["size"] != 3 {
		t.Errorf("组员：%v", got)
	}
	if ids, _ := got["members"].([]string); len(ids) != 3 || ids[1] != "inc-b" {
		t.Errorf("给了组里各起时带上事件号：%v", got["members"])
	}
	if _, ok := incidentRow(&aiops.Incident{ID: "inc-x"})["coGroup"]; ok {
		t.Error("不在组里不带")
	}
}
