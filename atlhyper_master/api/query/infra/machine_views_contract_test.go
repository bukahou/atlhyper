package infra

import (
	"encoding/json"
	"net/http"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

// 代理什么都没采到时（数组缺省、读数为零），接口输出仍须符合规格：数组是数组（⛔ null），等级在枚举里
var sparseNodes = []metrics.NodeMetrics{
	{NodeName: "bare"},
	{NodeName: "with-hardware", Hardware: &metrics.NodeHardware{}},
}

func TestMachineViews_SparseDataMatchesSpec(t *testing.T) {
	q := &OTelQuery{store: &querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": {OTel: &cluster.OTelSnapshot{MetricsNodes: sparseNodes}}}}}
	rows, err := (&HomeQuery{Nodes: q, Outside: homeStub{outside: []model.MachineView{{Name: "vm-1", State: model.MachineWaiting, Status: model.ViewStatus{Tone: model.ToneUnknown, Code: model.NodeStatusUnknown}, Docker: model.MachineDockerWaiting}}}}).ListMachineRows(t.Context(), "c1")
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
