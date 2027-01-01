package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/model_v3/agent"
)

type clustersQuery struct {
	service.Query
	list []agent.ClusterInfo
}

func (q clustersQuery) ListClusters(context.Context) ([]agent.ClusterInfo, error) { return q.list, nil }

// 集群列表：填满时与规格逐项一致
func TestClusterList_MatchesSpec(t *testing.T) {
	var info agent.ClusterInfo
	contract.Fill(&info, agent.StatusOnline)
	rec := httptest.NewRecorder()
	NewClusterHandler(clustersQuery{list: []agent.ClusterInfo{info}}).List(rec, httptest.NewRequest(http.MethodGet, "/api/v2/clusters", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/clusters", http.StatusOK, rec.Body.Bytes())
}
