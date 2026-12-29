package observe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

type otelStub struct {
	ObserveQuery
	otel *cluster.OTelSnapshot
}

func (s otelStub) GetOTelSnapshot(context.Context, string) (*cluster.OTelSnapshot, error) {
	return s.otel, nil
}

func (s otelStub) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return &cluster.ClusterSnapshot{OTel: s.otel}, nil
}

func TestTracesOverview_Snapshot(t *testing.T) {
	otel := &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop", SpanCount: 412, SuccessRate: 0.66, P95Ms: 1820, Weight: 10}},
		APMTopology: &apm.Topology{
			Nodes: []apm.TopologyNode{{Id: "postgresql:inv", Name: "postgresql:inv", Type: "database"}},
			Edges: []apm.TopologyEdge{{Source: "shop/checkout", Target: "postgresql:inv", TimeSharePct: 92}},
		},
	}
	h := NewObserveHandler(nil, otelStub{otel: otel})
	for name, c := range map[string]struct {
		query string
		code  int
	}{
		"默认窗口读快照":      {"cluster_id=c1&service=checkout", http.StatusOK},
		"不指定服务取最多的":    {"cluster_id=c1", http.StatusOK},
		"服务不在里面":       {"cluster_id=c1&service=nope", http.StatusNotFound},
		"缺 cluster_id": {"service=checkout", http.StatusBadRequest},
		"时间写法不对":       {"cluster_id=c1&time_range=xx", http.StatusBadRequest},
	} {
		rec := httptest.NewRecorder()
		h.TracesOverview(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces/overview?"+c.query, nil))
		if rec.Code != c.code {
			t.Errorf("%s：%d %s", name, rec.Code, rec.Body)
		}
		if name == "默认窗口读快照" {
			if !strings.Contains(rec.Body.String(), `"requests":4120`) {
				t.Errorf("只送来一成链路的，请求数要乘回去：%s", rec.Body)
			}
			contract.AssertResponse(t, http.MethodGet, "/api/v2/observe/traces/overview", http.StatusOK, rec.Body.Bytes())
		}
	}
}

// 快照到了但最近没有链路：200 + 空列表（不是 404「数据尚未就绪」，页面才不会显示「没取到」）
func TestTracesList_SnapshotWithoutTracesIsEmpty(t *testing.T) {
	h := NewObserveHandler(nil, otelStub{otel: &cluster.OTelSnapshot{}})
	rec := httptest.NewRecorder()
	h.TracesList(rec, httptest.NewRequest(http.MethodGet, "/api/v2/observe/traces?cluster_id=c1", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"traces":[]`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
