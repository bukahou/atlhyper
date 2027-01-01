package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

type fakeCounts struct{ out *model.ResourceCounts }

func (f fakeCounts) GetResourceCounts(context.Context, string) (*model.ResourceCounts, error) {
	return f.out, nil
}

func TestResourceCounts_Responses(t *testing.T) {
	for name, c := range map[string]struct {
		query string
		out   *model.ResourceCounts
		code  int
	}{
		"缺 cluster_id": {"", &model.ResourceCounts{}, http.StatusBadRequest},
		"还没有快照":        {"cluster_id=c1", nil, http.StatusNotFound},
		"有数据":          {"cluster_id=c1", &model.ResourceCounts{}, http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		NewResourceCountsHandler(fakeCounts{c.out}).Get(rec, httptest.NewRequest(http.MethodGet, "/api/v2/resources/counts?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d", name, rec.Code)
		}
	}
}
