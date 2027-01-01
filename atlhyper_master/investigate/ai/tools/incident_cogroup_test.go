package tools

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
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

// 组的种类：工具输出带 kind（同一次发布的另带是哪一次发布），两个查事件工具的说明按全部种类逐一写（从种类清单渲染），
// 不再一律写成「同一时刻」
func TestIncidentRow_CoGroupKind(t *testing.T) {
	release := &aiops.SyncedRelease{App: "shop", Revision: "abc1234"}
	member := &aiops.Incident{ID: "inc-b", CoGroup: &aiops.IncidentCoGroup{ID: "inc-a", Size: 3, Kind: model.CoGroupKindRelease, Release: release}}
	got, _ := incidentRow(member)["coGroup"].(map[string]any)
	if got["kind"] != model.CoGroupKindRelease || got["release"] != release {
		t.Errorf("同一次发布的组：%v", got)
	}
	node := &aiops.Incident{ID: "inc-c", CoGroup: &aiops.IncidentCoGroup{ID: "inc-n", Size: 2, Kind: model.CoGroupKindNode}}
	if got, _ := incidentRow(node)["coGroup"].(map[string]any); got["kind"] != model.CoGroupKindNode || got["release"] != nil {
		t.Errorf("节点的组：%v", got)
	}
	for _, kind := range model.CoGroupKinds {
		if !strings.Contains(coGroupFieldText, kind+" ") || coGroupKindText[kind] == "" {
			t.Errorf("组的种类 %s 没写进工具说明：%s", kind, coGroupFieldText)
		}
	}
	if !strings.Contains(coGroupFieldText, "同一次发布") || strings.HasPrefix(coGroupFieldText, "在同一时刻一起出问题的一组") {
		t.Errorf("说明按种类写：%s", coGroupFieldText)
	}
}
