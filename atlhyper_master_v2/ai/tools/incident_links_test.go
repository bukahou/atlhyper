package tools

import (
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/testtools"
)

// get_incident 带拓扑归并的 root / impacted：与事件详情同一份字段（同一个类型、同样的 JSON）
func TestIncidentDetailForModel_RootAndImpacted(t *testing.T) {
	f := newQuestionFixture()
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	path := []aiops.LinkPathStep{{EntityKey: "shop/service/gateway"}, {EntityKey: "shop/service/checkout", Edge: "calls"}}
	f.incidentDetail = &aiops.IncidentDetail{Incident: *f.incidents[0]}
	f.incidentDetail.Root = &aiops.IncidentLinkRef{IncidentID: "inc-root", Subject: "shop/deployment/checkout", SubjectType: "deployment", SubjectNamespace: "shop",
		SubjectName: "checkout", State: aiops.StateIncident, Severity: "high", Path: path, LinkedAt: &at}
	f.incidentDetail.Impacted = []aiops.IncidentLinkRef{{IncidentID: "inc-web", Subject: "shop/ingress/web", SubjectType: "ingress", SubjectNamespace: "shop",
		SubjectName: "web", State: aiops.StateRecovery, Severity: "low", Path: path, LinkedAt: &at}}
	got := askTool(t, f, "get_incident", `{"incident_id":"inc-0000000000000001"}`, allowAll)
	for key, want := range map[string]any{"root": f.incidentDetail.Root, "impacted": f.incidentDetail.Impacted} {
		// 详情页那一份序列化后再读回（与工具结果同样经过一次 JSON），逐字比较
		var page any
		_ = json.Unmarshal([]byte(mustJSON(want)), &page)
		if mustJSON(got[key]) != mustJSON(page) {
			t.Errorf("%s = %s, want %s", key, mustJSON(got[key]), mustJSON(page))
		}
	}
	if pathOf(got, "impacted", 0, "path", 1, "edge") != "calls" {
		t.Errorf("受影响一起的路径：%v", pathOf(got, "impacted", 0, "path"))
	}
}

// 对照：没有归并关系时 root 为 null、impacted 为空数组（不是没有这两项）
func TestIncidentDetailForModel_NoLinks(t *testing.T) {
	f := newQuestionFixture()
	f.incidentDetail = &aiops.IncidentDetail{Incident: *f.incidents[0]}
	got := askTool(t, f, "get_incident", `{"incident_id":"inc-0000000000000001"}`, allowAll)
	root, hasRoot := got["root"]
	impacted, hasImpacted := got["impacted"]
	if !hasRoot || root != nil || !hasImpacted || mustJSON(impacted) != "[]" {
		t.Errorf("root = %v (%v), impacted = %v (%v)", root, hasRoot, impacted, hasImpacted)
	}
}

// 另一端的主体在测试工具名单命名空间里的去掉
func TestLinksOf_HidesTestToolNamespaces(t *testing.T) {
	detail := &aiops.IncidentDetail{}
	detail.Root = &aiops.IncidentLinkRef{IncidentID: "inc-root", Subject: "tool-ns/service/probe", SubjectNamespace: "tool-ns"}
	detail.Impacted = []aiops.IncidentLinkRef{
		{IncidentID: "inc-a", Subject: "tool-ns/service/a", SubjectNamespace: "tool-ns"},
		{IncidentID: "inc-b", Subject: "shop/service/b", SubjectNamespace: "shop"},
	}
	root, impacted := linksOf(testtools.List{Namespaces: testtools.Namespaces{"tool-ns"}}, detail)
	if root != nil || len(impacted) != 1 || impacted[0].IncidentID != "inc-b" {
		t.Errorf("root = %+v, impacted = %+v", root, impacted)
	}
	// 阳性对照：名单为空时原样
	if root, impacted := linksOf(testtools.List{}, detail); root == nil || len(impacted) != 2 {
		t.Errorf("名单为空：root = %+v, impacted = %+v", root, impacted)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
