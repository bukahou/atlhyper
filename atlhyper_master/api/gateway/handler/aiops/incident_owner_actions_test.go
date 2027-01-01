package aiops

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 处理人那一栏能做的动作由后端按看的人给（页面照着出按钮）：进行中的事件按权限、处理人是谁、是否在等接手；关闭了的没有
func TestIncidentDetail_OwnerActions(t *testing.T) {
	type action struct {
		Kind       string  `json:"kind"`
		Primary    bool    `json:"primary"`
		Locked     bool    `json:"locked"`
		Permission *string `json:"permission"`
	}
	claim, claimPrimary := action{Kind: "claim"}, action{Kind: "claim", Primary: true}
	handoff, release := action{Kind: "handoff"}, action{Kind: "release"}
	need := "incident.manage"
	locked := func(kind string) action { return action{Kind: kind, Locked: true, Permission: &need} }
	const me, other = int64(7), int64(8)

	planned := &aiops.IncidentExpected{Kind: aiops.ExpectedKindRollout, Label: "web"}
	cases := []struct {
		name     string
		state    aiops.EntityState
		owner    *aiops.IncidentOwner
		expected *aiops.IncidentExpected
		level    int
		want     []action
	}{
		{"没人认领、没有管理权限：认领与转交带锁", aiops.StateIncident, nil, nil, middleware.RoleMember, []action{locked("claim"), locked("handoff")}},
		{"没人认领", aiops.StateIncident, nil, nil, middleware.RoleOperator, []action{claimPrimary, handoff}},
		{"自己在处理：不给认领", aiops.StateWarning, &aiops.IncidentOwner{UserID: me}, nil, middleware.RoleOperator, []action{handoff, release}},
		{"转交给自己、还在等接手：认领就是接手", aiops.StateIncident, &aiops.IncidentOwner{UserID: me, Awaiting: true}, nil, middleware.RoleOperator, []action{claimPrimary, handoff, release}},
		{"别人在处理", aiops.StateIncident, &aiops.IncidentOwner{UserID: other}, nil, middleware.RoleOperator, []action{claim, handoff, release}},
		{"已关闭：都没有", aiops.StateStable, &aiops.IncidentOwner{UserID: me}, nil, middleware.RoleOperator, []action{}},
		{"恢复观察中：都没有", aiops.StateRecovery, nil, nil, middleware.RoleOperator, []action{}},
		{"计划内的中断：能认领，不推荐", aiops.StateIncident, nil, planned, middleware.RoleOperator, []action{claim, handoff}},
		{"计划内的中断转交给自己：认领就是接手", aiops.StateIncident, &aiops.IncidentOwner{UserID: me, Awaiting: true}, planned, middleware.RoleOperator, []action{claimPrimary, handoff, release}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			inc := closedWorkloadIncident()
			inc.State, inc.Owner, inc.Expected = c.state, c.owner, c.expected
			h := NewAIOpsIncidentHandler(&stubIncidentQuery{detail: &aiops.IncidentDetail{Incident: inc}})
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/v2/aiops/incidents/{id}", h.Detail)
			req := httptest.NewRequest(http.MethodGet, "/api/v2/aiops/incidents/inc-1", nil)
			req = req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: me, Name: "u", Level: c.level}))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			var body struct {
				OwnerActions *[]action `json:"ownerActions"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.OwnerActions == nil {
				t.Fatalf("应给 ownerActions（没有时是空数组）：%s", rec.Body.String())
			}
			if !reflect.DeepEqual(*body.OwnerActions, c.want) {
				t.Errorf("动作 %+v，应为 %+v", *body.OwnerActions, c.want)
			}
		})
	}
}

// 处理人动作要的权限名与网关权限表一致（认领、转交、放手的接口按 incident.manage 管）
func TestOwnerManagePermission_MatchesGateway(t *testing.T) {
	if aiops.OwnerManagePermission != string(middleware.PermIncidentManage) {
		t.Errorf("OwnerManagePermission = %q", aiops.OwnerManagePermission)
	}
}
