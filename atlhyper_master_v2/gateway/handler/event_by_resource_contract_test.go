package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

type eventsByResourceQuery struct {
	service.Query
	events []cluster.Event
}

func (q eventsByResourceQuery) GetEventsByResource(context.Context, string, string, string, string) ([]cluster.Event, error) {
	return q.events, nil
}

// 按资源查事件：与事件列表同一种形状，与规格一致
func TestEventsByResource_MatchesSpec(t *testing.T) {
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	events := []cluster.Event{
		{CommonMeta: model_v3.CommonMeta{Name: "web-1.abc", Namespace: "shop"}, Type: "Warning", Reason: "BackOff", Message: "back-off restarting",
			Source: "kubelet", InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "web-1"}, Count: 3, FirstTimestamp: at, LastTimestamp: at},
		{CommonMeta: model_v3.CommonMeta{Name: "web-1.def", Namespace: "shop"}, Type: "Normal", Reason: "Pulled", Message: "pulled",
			InvolvedObject: model_v3.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "web-1"}, Count: 1, FirstTimestamp: at, LastTimestamp: at},
	}
	rec := httptest.NewRecorder()
	NewEventHandler(eventsByResourceQuery{events: events}).ListByResource(rec,
		httptest.NewRequest(http.MethodGet, "/api/v2/events/by-resource?cluster_id=c1&kind=Pod&namespace=shop&name=web-1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/events/by-resource", http.StatusOK, rec.Body.Bytes())

	rec = httptest.NewRecorder()
	NewEventHandler(eventsByResourceQuery{}).ListByResource(rec, httptest.NewRequest(http.MethodGet, "/api/v2/events/by-resource?cluster_id=c1", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("缺参数：%d", rec.Code)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/events/by-resource", rec.Code, rec.Body.Bytes())
}
