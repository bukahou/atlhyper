package aiops

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 访客（0 级）看条件开的事件：给盯的是哪一种错误（指纹、服务、类型）；调用别人出的错，被调的路径是内容级，隐去（与错误页同一条规则）
func TestIncidentDetailConditionTargetLevel0(t *testing.T) {
	target := model.ConditionTargetOfError("0123456789abcdef", &model.ErrorGroupBrief{Fingerprint: "0123456789abcdef", Service: "gateway",
		Namespace: "shop", Type: "", Operation: "POST /history.v1.HistoryService/GetProgress", Call: true})
	h := NewAIOpsIncidentHandler(&stubIncidentQuery{detail: &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", Source: "condition", ConditionID: "c-1"}}, target: target})
	get := func(level int) map[string]any {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-1", nil)
		req.SetPathValue("id", "inc-1")
		if level >= 0 {
			req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 2, Name: "u", Level: level}))
		}
		rec := httptest.NewRecorder()
		h.Detail(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		ct, _ := out["conditionTarget"].(map[string]any)
		return ct
	}
	guest := get(-1)
	eg, _ := guest["errorGroup"].(map[string]any)
	if guest["kind"] != "error_group" || eg["fingerprint"] != "0123456789abcdef" || eg["service"] != "gateway" || eg["operation"] != "" || eg["operationHidden"] != true {
		t.Errorf("访客：%v", guest)
	}
	viewer := get(middleware.RoleViewer)
	if eg, _ := viewer["errorGroup"].(map[string]any); eg["operation"] != "POST /history.v1.HistoryService/GetProgress" {
		t.Errorf("有 traces.read 的人看得到被调的路径：%v", viewer)
	}
}
