package changes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
)

type fakeReleases struct {
	from, to time.Time
	out      *model.ServiceReleases
}

func (f *fakeReleases) ServiceReleases(_ context.Context, _, _, _ string, from, to time.Time) (*model.ServiceReleases, error) {
	f.from, f.to = from, to
	return f.out, nil
}

func TestServiceReleases_WindowAndSpec(t *testing.T) {
	before := &model.ReleaseWindow{From: "2026-01-01T00:00:00Z", To: "2026-01-01T00:30:00Z", Requests: 10, ErrorPct: 1.5, P95Ms: 120}
	after := *before
	after.Partial = true
	svc := &fakeReleases{out: &model.ServiceReleases{Workload: "shop/deployment/web", SideMinutes: 30, Releases: []model.ServiceRelease{
		{At: "2026-01-01T00:30:00Z", Change: model.ChangeItem{ID: "1", At: "2026-01-01T00:30:00Z", Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/web", Kind: "deployment", Namespace: "shop", Name: "web"},
			Detail: []byte(`{"images":[{"container":"web","from":"a","to":"b"}]}`), Source: "k8s", Origin: "argocd"},
			Compare: &model.ReleaseCompare{Status: model.ReleaseCompareOK, Before: before, After: &after}},
		{At: "2026-01-01T00:00:00Z", Change: model.ChangeItem{ID: "2", At: "2026-01-01T00:00:00Z", Kind: "rollout", Entity: model.ChangeEntity{Key: "shop/deployment/web"}, Detail: []byte(`{}`), Source: "k8s", Origin: "unknown"}},
	}}}
	h := NewServiceReleasesHandler(svc)
	h.now = func() time.Time { return hNow }
	call := func(query string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v2/observe/services/shop/web/releases?"+query, nil)
		req.SetPathValue("namespace", "shop")
		req.SetPathValue("name", "web")
		rec := httptest.NewRecorder()
		h.List(rec, req)
		return rec
	}
	rec := call("cluster_id=c1&time_range=24h")
	if rec.Code != http.StatusOK || !svc.to.Equal(hNow) || !svc.from.Equal(hNow.Add(-24*time.Hour)) {
		t.Fatalf("status %d window %v %v", rec.Code, svc.from, svc.to)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/observe/services/{namespace}/{name}/releases", rec.Code, rec.Body.Bytes())
	if call("cluster_id=c1&start_time=2026-11-30T00:00:00Z&end_time=2026-11-30T01:00:00Z").Code != http.StatusOK || svc.to.Sub(svc.from) != time.Hour {
		t.Errorf("start/end：%v %v", svc.from, svc.to)
	}
	for _, bad := range []string{"cluster_id=c1&time_range=x", "cluster_id=c1&start_time=2026-11-30T01:00:00Z&end_time=2026-11-30T00:00:00Z", "time_range=1h"} {
		if rec := call(bad); rec.Code != http.StatusBadRequest {
			t.Errorf("%s：%d", bad, rec.Code)
		}
	}
}
