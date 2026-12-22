package query

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// 代理什么都没采到时（数组缺省、读数为零），接口输出仍须符合规格：数组是数组（⛔ null），等级在枚举里
var sparseNodes = []metrics.NodeMetrics{
	{NodeName: "bare"},
	{NodeName: "with-hardware", Hardware: &metrics.NodeHardware{}},
}

func TestNodeMetricsViews_SparseDataMatchesSpec(t *testing.T) {
	body, err := json.Marshal(map[string]any{"message": "ok", "data": nodeViews(t, sparseNodes...), "window": model.WindowAt(time.Now())})
	if err != nil {
		t.Fatal(err)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/observe/metrics/nodes", http.StatusOK, body)
}

func TestHardwareHealth_SparseDataMatchesSpec(t *testing.T) {
	store := &mockStoreForOverview{snapshots: map[string]*cluster.ClusterSnapshot{
		"c1": {OTel: &cluster.OTelSnapshot{MetricsNodes: sparseNodes}},
	}}
	health, err := (&OTelQuery{store: store}).GetHardwareHealth(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"message": "ok", "data": health})
	if err != nil {
		t.Fatal(err)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/observe/metrics/hardware", http.StatusOK, body)
}

func TestNodePods_MatchesSpec(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		nodePod("limited", "Running", "40m", "100Mi", "1000m", "200Mi"),
		nodePod("done", "Succeeded", "", "", "", ""),
	}}
	out, err := NewK8sQuery(&snapStore{snap: snap}).GetNodePods(context.Background(), "c1", "node-a", model.NodePodSortCPUPct)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"message": "ok", "data": out, "collection": convert.ListCollectionOf(snap, cluster.StaleKindPods, time.Now())})
	if err != nil {
		t.Fatal(err)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/pods/on-node", http.StatusOK, body)
}
