package k8s

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/model/cluster"
)

// 还没有快照：其余查询不该被调到
type noSnapshotStub struct{ service.Query }

func (noSnapshotStub) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return nil, nil
}

// 集群还没上报快照时，清单不说「这一类还没有对象」，而是 404 + no_snapshot（规格里写着）
func TestK8sLists_NoSnapshot(t *testing.T) {
	s := noSnapshotStub{}
	for _, k := range listKinds {
		rec := httptest.NewRecorder()
		listOf(s, k.staleKind)(rec, httptest.NewRequest(http.MethodGet, k.path+"?cluster_id=c1", nil))
		var got struct{ Code string }
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		if rec.Code != http.StatusNotFound || got.Code != "no_snapshot" {
			t.Errorf("%s：%d %s", k.path, rec.Code, rec.Body)
		}
		contract.AssertValid(t, http.MethodGet, k.path, rec.Code, rec.Body.Bytes())
	}
}
