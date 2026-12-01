package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/model"
)

type fakeServiceList struct{ out *model.ServiceListView }

func (f fakeServiceList) ListServiceRows(context.Context, string) (*model.ServiceListView, error) {
	return f.out, nil
}

func TestServices_Responses(t *testing.T) {
	ok := &model.ServiceListView{
		Items: []model.ServiceRow{{Name: "checkout", Namespace: "shop", RPS: 12.5, ErrorPct: 0.4, P50Ms: 20, P95Ms: 80, P99Ms: 120,
			Pods:   &model.ServicePods{Ready: 2, Total: 3},
			Series: model.ServiceSeries{RPS: []float64{1, 2}, P95Ms: []float64{70, 80}},
			Status: model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceAffected}},
			{Name: "batch", Namespace: "ops", Series: model.ServiceSeries{RPS: []float64{}, P95Ms: []float64{}}, Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}}},
		Facets: model.ServiceFacets{Namespaces: []model.NamespaceFacet{{Name: "shop", Count: 1}, {Name: "ops", Count: 1}}},
	}
	for name, c := range map[string]struct {
		query string
		out   *model.ServiceListView
		code  int
	}{
		"成功":           {"cluster_id=c1", ok, http.StatusOK},
		"缺 cluster_id": {"", ok, http.StatusBadRequest},
		"还没有链路数据":      {"cluster_id=c1", nil, http.StatusNotFound},
	} {
		rec := httptest.NewRecorder()
		NewServicesHandler(fakeServiceList{c.out}).List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/services?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if c.code == http.StatusOK {
			contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/services", http.StatusOK, rec.Body.Bytes())
		}
	}
}
