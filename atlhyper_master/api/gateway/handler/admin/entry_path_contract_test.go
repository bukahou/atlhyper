package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
)

// stubEntryPaths 返回填满的视图与声明，校验响应形状与规格一致
type stubEntryPaths struct {
	declared model.EntryComponentInput
	removed  int64
}

func (s *stubEntryPaths) View(_ context.Context, clusterID string) (*model.EntryPathView, error) {
	return &model.EntryPathView{
		ClusterID: clusterID,
		Derived: model.EntryPathDerived{
			HasSnapshot: true,
			Gateways: []model.EntryGateway{
				{Namespace: "gw", Name: "main", ClassName: "class-a", Routes: []string{"shop/web"}, Hosts: []string{"shop.example.com"}, WorkloadUnknown: "no_selector"},
				{Namespace: "edge", Name: "inner", ClassName: "class-b", Routes: []string{"shop/api"}, Hosts: []string{"api.example.com"},
					Workload: &model.WorkloadRef{Namespace: "edge", Kind: "Deployment", Name: "inner-proxy"}},
			},
			Ingresses: []model.EntryIngress{{Namespace: "legacy", Name: "site", ClassName: "nginx", Hosts: []string{"legacy.example.com"}}},
		},
		Declared:   []model.EntryComponentView{{ID: 1, Namespace: "edge", Kind: "Deployment", Name: "tunnel", Note: "公网流量先经过它", CreatedBy: "alice", CreatedAt: "2026-12-07T10:00:00Z"}},
		Candidates: []model.WorkloadRef{{Namespace: "kube-system", Kind: "DaemonSet", Name: "proxy"}},
		Options:    model.EntryPathOptions{Kinds: model.EntryComponentKinds, MaxItems: model.EntryComponentMax, NoteMaxLength: model.EntryComponentNoteMax},
	}, nil
}

func (s *stubEntryPaths) Declare(_ context.Context, _ string, in model.EntryComponentInput, actor string) (*model.EntryComponentView, error) {
	s.declared = in
	return &model.EntryComponentView{ID: 2, Namespace: *in.Namespace, Kind: *in.Kind, Name: *in.Name, Note: in.Note, CreatedBy: actor, CreatedAt: "2026-12-07T10:00:00Z"}, nil
}

func (s *stubEntryPaths) Remove(_ context.Context, _ string, id int64) error {
	s.removed = id
	return nil
}

func TestEntryPathHandler_MatchesSpec(t *testing.T) {
	stub := &stubEntryPaths{}
	h := NewEntryPathHandler(stub)

	req := httptest.NewRequest(http.MethodGet, "/api/v2/admin/clusters/c1/entry-path", nil)
	req.SetPathValue(clusterIDPathParam, "c1")
	rec := httptest.NewRecorder()
	h.View(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("View = %d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/admin/clusters/{clusterId}/entry-path", http.StatusOK, rec.Body.Bytes())

	req = httptest.NewRequest(http.MethodPost, "/api/v2/admin/clusters/c1/entry-path/components",
		strings.NewReader(`{"namespace":"edge","kind":"Deployment","name":"tunnel","note":"公网流量先经过它"}`))
	req.SetPathValue(clusterIDPathParam, "c1")
	rec = httptest.NewRecorder()
	h.Declare(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("Declare = %d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/admin/clusters/{clusterId}/entry-path/components", http.StatusCreated, rec.Body.Bytes())

	req = httptest.NewRequest(http.MethodPost, "/api/v2/admin/clusters/c1/entry-path/components", strings.NewReader(`{"namespace":"edge","bogus":1}`))
	req.SetPathValue(clusterIDPathParam, "c1")
	rec = httptest.NewRecorder()
	h.Declare(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("未知字段 = %d，want 400", rec.Code)
	}

	req = httptest.NewRequest(http.MethodDelete, "/api/v2/admin/clusters/c1/entry-path/components/7", nil)
	req.SetPathValue(clusterIDPathParam, "c1")
	req.SetPathValue("id", "7")
	rec = httptest.NewRecorder()
	h.Remove(rec, req)
	if rec.Code != http.StatusOK || stub.removed != 7 {
		t.Errorf("Remove = %d，删的编号 %d", rec.Code, stub.removed)
	}
	req.SetPathValue("id", "x")
	rec = httptest.NewRecorder()
	h.Remove(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("编号不合格 = %d，want 400", rec.Code)
	}
}
