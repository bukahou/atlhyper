package slo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

type sloMoreQuery struct {
	service.Query
	history *model.SLODomainHistoryResponse
	errors  *model.SLODomainErrorsResponse
	targets []model.SLOTargetResponse
	otel    *cluster.OTelSnapshot
}

func (q sloMoreQuery) GetSLODomainHistory(context.Context, string, string, string) (*model.SLODomainHistoryResponse, error) {
	return q.history, nil
}
func (q sloMoreQuery) GetSLODomainErrors(context.Context, string, string, string) (*model.SLODomainErrorsResponse, error) {
	return q.errors, nil
}
func (q sloMoreQuery) GetSLOTargets(context.Context, string) ([]model.SLOTargetResponse, error) {
	return q.targets, nil
}
func (q sloMoreQuery) GetOTelSnapshot(context.Context, string) (*cluster.OTelSnapshot, error) {
	return q.otel, nil
}
func (q sloMoreQuery) GetSLORouteMappingsByDomain(context.Context, string, string) ([]*model.SLORouteMapping, error) {
	return nil, nil
}
func (q sloMoreQuery) ListClusters(context.Context) ([]agent.ClusterInfo, error) {
	return []agent.ClusterInfo{{ClusterID: "c1"}}, nil
}

type sloTargetOps struct {
	service.Ops
	saved *model.UpdateSLOTargetRequest
}

func (o *sloTargetOps) UpsertSLOTarget(_ context.Context, req *model.UpdateSLOTargetRequest) error {
	o.saved = req
	return nil
}

// 历史、延迟分布、目标（读与写）的响应与规格一致
func TestSLOHistoryLatencyTargets_MatchSpec(t *testing.T) {
	var history model.SLODomainHistoryResponse
	contract.Fill(&history)
	var target model.SLOTargetResponse
	contract.Fill(&target)
	target.WindowDays = 7
	otel := &cluster.OTelSnapshot{SLOIngress: []slomodel.IngressSLO{{
		ServiceKey: "shop-web", TotalRequests: 10, RPS: 1, P50Ms: 5, P95Ms: 20, P99Ms: 40, AvgMs: 8,
		StatusCodes:    []slomodel.StatusCodeCount{{Code: "200", Count: 10}},
		Methods:        []slomodel.MethodCount{{Method: "GET", Count: 10}},
		LatencyBuckets: []slomodel.LatencyBucket{{LE: 10, Count: 6}, {LE: 50, Count: 3}, {Inf: true, Count: 1}},
	}}}
	var errorsResp model.SLODomainErrorsResponse
	contract.Fill(&errorsResp)
	ts := contract.FixedTime.Format("2006-01-02T15:04:05Z07:00")
	errorsResp.Window, errorsResp.From, errorsResp.To = "7d", ts, ts
	for _, b := range [][]model.SLOErrorBucket{errorsResp.Buckets, errorsResp.Peaks} {
		for i := range b {
			b[i].From, b[i].To = ts, ts
		}
	}
	q := sloMoreQuery{history: &history, errors: &errorsResp, targets: []model.SLOTargetResponse{target}, otel: otel}
	ops := &sloTargetOps{}
	h := NewSLOHandler(q, ops)

	get := func(handle http.HandlerFunc, target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handle(rec, httptest.NewRequest(http.MethodGet, target, nil))
		return rec
	}
	rec := get(h.DomainHistory, "/api/v2/slo/domains/history?cluster_id=c1&host=shop.example.com")
	if rec.Code != http.StatusOK {
		t.Fatalf("history：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/slo/domains/history", http.StatusOK, rec.Body.Bytes())

	rec = get(h.DomainErrors, "/api/v2/slo/domains/errors?cluster_id=c1&host=shop.example.com&time_range=7d")
	if rec.Code != http.StatusOK {
		t.Fatalf("errors：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/slo/domains/errors", http.StatusOK, rec.Body.Bytes())
	if rec := get(h.DomainErrors, "/api/v2/slo/domains/errors?cluster_id=c1&host=shop.example.com&time_range=2d"); rec.Code != http.StatusBadRequest {
		t.Errorf("窗口不认识应 400：%d", rec.Code)
	}

	rec = get(h.LatencyDistribution, "/api/v2/slo/domains/latency?cluster_id=c1&domain=shop.example.com")
	if rec.Code != http.StatusOK {
		t.Fatalf("latency：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/slo/domains/latency", http.StatusOK, rec.Body.Bytes())

	rec = get(h.Targets, "/api/v2/slo/targets?cluster_id=c1")
	if rec.Code != http.StatusOK {
		t.Fatalf("targets：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodGet, "/api/v2/slo/targets", http.StatusOK, rec.Body.Bytes())

	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.Targets(rec, httptest.NewRequest(http.MethodPut, "/api/v2/slo/targets", strings.NewReader(body)))
		return rec
	}
	// 不带集群：400，⛔ 不回落到「第一个集群」（多集群时是随机的）
	for _, c := range []struct {
		handle       http.HandlerFunc
		target, spec string
	}{
		{h.DomainHistory, "/api/v2/slo/domains/history?host=shop.example.com", "/api/v2/slo/domains/history"},
		{h.DomainErrors, "/api/v2/slo/domains/errors?host=shop.example.com", "/api/v2/slo/domains/errors"},
		{h.LatencyDistribution, "/api/v2/slo/domains/latency?domain=shop.example.com", "/api/v2/slo/domains/latency"},
		{h.Targets, "/api/v2/slo/targets", "/api/v2/slo/targets"},
	} {
		rec := get(c.handle, c.target)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s 缺 cluster_id：%d %s", c.target, rec.Code, rec.Body)
			continue
		}
		contract.AssertValid(t, http.MethodGet, c.spec, http.StatusBadRequest, rec.Body.Bytes())
	}
	if rec := put(`{"host":"shop.example.com","windowDays":7,"availabilityTarget":99.9,"p95LatencyTarget":300}`); rec.Code != http.StatusBadRequest || ops.saved != nil {
		t.Errorf("put 缺 clusterId 应 400、不写：%d %s", rec.Code, rec.Body)
	}
	rec = put(`{"clusterId":"c1","host":"shop.example.com","windowDays":7,"availabilityTarget":99.9,"p95LatencyTarget":300}`)
	if rec.Code != http.StatusOK || ops.saved == nil || ops.saved.ClusterID != "c1" {
		t.Fatalf("put：%d %s saved=%+v", rec.Code, rec.Body, ops.saved)
	}
	contract.AssertValid(t, http.MethodPut, "/api/v2/slo/targets", http.StatusOK, rec.Body.Bytes())

	for _, bad := range []string{`{"host":"shop.example.com","windowDays":5,"availabilityTarget":99,"p95LatencyTarget":300}`, `not json`} {
		rec = put(bad)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s：%d", bad, rec.Code)
		}
		contract.AssertValid(t, http.MethodPut, "/api/v2/slo/targets", http.StatusBadRequest, rec.Body.Bytes())
	}
}
