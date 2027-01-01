package observe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

type nicChanges struct {
	asked model.ChangeListQuery
	fail  error
}

func (f *nicChanges) ListChanges(_ context.Context, q model.ChangeListQuery) (*model.ChangeListResponse, error) {
	f.asked = q
	if f.fail != nil {
		return nil, f.fail
	}
	return &model.ChangeListResponse{Items: []model.ChangeItem{
		{At: "2026-12-20T00:51:00Z", Kind: changes.KindNodeNICDown, Detail: []byte(`{"nic":"eno1","times":3,"spanSeconds":600}`)},
		{At: "2026-12-19T22:00:00Z", Kind: changes.KindNodeNICDown, Detail: []byte(`{"nic":"eno1","times":1}`)},
	}}, nil
}

// seriesQuery 只给带 1 小时预聚合曲线的快照
type seriesQuery struct {
	service.QueryOTel
	service.QueryHistory
}

func (seriesQuery) GetOTelSnapshot(context.Context, string) (*cluster.OTelSnapshot, error) {
	return &cluster.OTelSnapshot{NodeMetricsSeries: []cluster.NodeMetricsTimeSeries{{NodeName: "node-1",
		Points: []cluster.NodeMetricsPoint{{Timestamp: time.Now().Add(-time.Minute), CPUPct: 1}}}}}, nil
}
func (seriesQuery) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return nil, nil
}
func (seriesQuery) ServiceUsualRanges(context.Context, string, string, string, *string) ([]model.ServiceMetricRange, error) {
	return nil, nil
}

func nodeHistory(t *testing.T, src NodeChanges) model.NodeMetricsHistoryResponse {
	t.Helper()
	h := NewNodeMetricsHandler(seriesQuery{}, nil, src, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/node-metrics/{name}/history", h.History)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/node-metrics/node-1/history?cluster_id=c1&hours=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/node-metrics/{name}/history", http.StatusOK, rec.Body.Bytes(), "nicDrops[].at", "nicDrops[].nic", "nicDrops[].times",
		"stepSeconds", "dataFrom", "data{}[].min", "data{}[].max", "data{}[].hours", "mounts", "mounts[].*", "disks", "disks[].*") // 存着的才有，见 long_history_test.go
	var out model.NodeMetricsHistoryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// 节点曲线带上这一段里网卡断开过的时刻；读不到记录时曲线照给
func TestNodeHistory_NICDropMarks(t *testing.T) {
	src := &nicChanges{}
	got := nodeHistory(t, src)
	if len(got.NICDrops) != 2 || got.NICDrops[0].At != "2026-12-19T22:00:00Z" || got.NICDrops[1] != (model.NICDropMark{At: "2026-12-20T00:51:00Z", NIC: "eno1", Times: 3}) {
		t.Errorf("按时间先后：%+v", got.NICDrops)
	}
	if q := src.asked; q.EntityKey != "_cluster/node/node-1" || len(q.Kinds) != 1 || q.Kinds[0] != changes.KindNodeNICDown || q.To.Sub(q.From) != time.Hour {
		t.Errorf("只查这台节点、这一段、这一种：%+v", q)
	}
	if got := nodeHistory(t, &nicChanges{fail: errors.New("库忙")}); got.NICDrops == nil || len(got.NICDrops) != 0 || len(got.Data["cpu"]) != 1 {
		t.Errorf("读不到时不标、曲线照给：%+v", got)
	}
}
