package query

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// 代理什么都没采到时（数组缺省、读数为零），接口输出仍须符合规格：数组是数组（⛔ null），等级在枚举里
var sparseNodes = []metrics.NodeMetrics{
	{NodeName: "bare"},
	{NodeName: "with-hardware", Hardware: &metrics.NodeHardware{}},
}

func TestMachineViews_SparseDataMatchesSpec(t *testing.T) {
	q := &OTelQuery{store: &mockStoreForOverview{snapshots: map[string]*cluster.ClusterSnapshot{"c1": {OTel: &cluster.OTelSnapshot{MetricsNodes: sparseNodes}}}}}
	rows, err := (&HomeQuery{nodes: q, outside: homeStub{outside: []model.MachineView{{Name: "vm-1", State: model.MachineWaiting, Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.NodeStatusUnknown}, Docker: model.MachineDockerWaiting}}}}).ListMachineRows(t.Context(), "c1")
	if err != nil || len(rows.Rows) != 3 {
		t.Fatalf("%+v %v", rows, err)
	}
	detail, err := q.GetNodeDetail(t.Context(), "c1", "bare")
	if err != nil {
		t.Fatal(err)
	}
	for path, out := range map[string]any{
		"/api/v2/observe/machines":             rows,
		"/api/v2/observe/metrics/nodes/{name}": map[string]any{"message": "ok", "data": detail},
	} {
		body, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		contract.AssertValid(t, http.MethodGet, path, http.StatusOK, body)
	}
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
