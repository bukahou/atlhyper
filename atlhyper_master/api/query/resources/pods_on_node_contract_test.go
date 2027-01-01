package resources

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/convert"
	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

func TestNodePods_MatchesSpec(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		nodePod("limited", "Running", "40m", "100Mi", "1000m", "200Mi"),
		nodePod("done", "Succeeded", "", "", "", ""),
	}}
	out, err := NewK8sQuery(&querytest.SnapStore{Snap: snap}).GetNodePods(context.Background(), "c1", "node-a", model.NodePodSortCPUPct)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"message": "ok", "data": out, "collection": convert.ListCollectionOf(snap, cluster.StaleKindPods, time.Now())})
	if err != nil {
		t.Fatal(err)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/pods/on-node", http.StatusOK, body)
}
