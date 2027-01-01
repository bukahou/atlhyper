package aiops

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 被调方的主机来自链路属性：没有链路权限的人在事件列表、详情、故障链里都拿不到；有的拿得到。数据库的种类与库名在服务拓扑上人人看得到，照给
func TestIncidentPeersByLevel(t *testing.T) {
	const database, outside = "cache.shop", "pay.example.net"
	inc := closedWorkloadIncident()
	inc.Blamed = &aiops.DependencyBlame{Kind: aiops.SharedExternal, Name: outside, Callers: 2, Worse: 2}
	inc.CoGroup = &aiops.IncidentCoGroup{ID: inc.ID, Kind: model.CoGroupKindDependency, Shared: &aiops.SharedObject{Kind: aiops.SharedDatabase, Name: "redis", Address: database, Source: true}}
	chainOf := func(b *aiops.DependencyBlame) *model.IncidentChain {
		lane := model.ChainLane{Key: "lane-1", Type: "dependency", Entity: model.ChainEntity{Key: "/external/source", Kind: b.Kind, Name: b.Name}, Blamed: b}
		return &model.IncidentChain{Lanes: []model.ChainLane{lane}, Spread: model.ChainSpread{Rows: []model.SpreadRow{{Lane: "lane-1", Name: b.Shared().Title(), Type: b.Kind, Role: model.SpreadSource}, {Name: "cart"}}}}
	}
	detail := &aiops.IncidentDetail{Incident: inc}
	h := NewAIOpsIncidentHandler(&stubIncidentQuery{detail: detail, incidents: []*aiops.Incident{&inc}})
	dbChain := chainOf(&aiops.DependencyBlame{Kind: aiops.SharedDatabase, Name: "redis", Address: database})
	hOutside := NewAIOpsIncidentHandler(&chainStub{detail: &aiops.IncidentDetail{}, out: chainOf(inc.Blamed)})
	hDB := NewAIOpsIncidentHandler(&chainStub{detail: &aiops.IncidentDetail{}, out: dbChain})
	for _, c := range []struct {
		path, pattern string
		handle        http.HandlerFunc
		secrets       []string
	}{
		{"/api/v2/aiops/incidents/inc-1", "GET /api/v2/aiops/incidents/{id}", h.Detail, []string{database, outside}},
		{"/api/v2/aiops/incidents?cluster_id=c1", "GET /api/v2/aiops/incidents", h.List, []string{database, outside}},
		{"/api/v2/aiops/incidents/inc-1/chain", "GET /api/v2/aiops/incidents/{id}/chain", hOutside.Chain, []string{outside}},
		{"/api/v2/aiops/incidents/inc-1/chain", "GET /api/v2/aiops/incidents/{id}/chain", hDB.Chain, []string{database}},
	} {
		for _, level := range []int{middleware.RoleMember, middleware.RoleViewer} {
			mux := http.NewServeMux()
			mux.HandleFunc(c.pattern, c.handle)
			req, rec := httptest.NewRequest(http.MethodGet, c.path, nil), httptest.NewRecorder()
			mux.ServeHTTP(rec, req.WithContext(middleware.WithPrincipal(req.Context(), middleware.Principal{UserID: 1, Level: level})))
			for _, secret := range c.secrets {
				if strings.Contains(rec.Body.String(), secret) != (level >= middleware.RoleViewer) {
					t.Errorf("%s 级 %d 给不给 %q 不对：%s", c.path, level, secret, rec.Body.String())
				}
			}
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"redis"`) && len(c.secrets) == 2 {
				t.Errorf("%s 级 %d：库的种类照给：%d %s", c.path, level, rec.Code, rec.Body.String())
			}
		}
	}
	if inc.Blamed.Name != outside || inc.CoGroup.Shared.Address != database || dbChain.Spread.Rows[0].Name != "redis@"+database {
		t.Error("不改原对象")
	}
}

func TestPeersPermission_MatchesGateway(t *testing.T) {
	if aiops.PeersPermission != string(middleware.PermTracesRead) {
		t.Errorf("PeersPermission = %q", aiops.PeersPermission)
	}
}
