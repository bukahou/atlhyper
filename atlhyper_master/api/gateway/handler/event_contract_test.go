package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler/handlertest"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// 只实现契约测试用到的查询，其余方法不会被调用
type contractQueryStub struct {
	service.Query
	overview *model.ClusterOverview
	events   []cluster.Event
	history  []*database.ClusterEvent
	// snap 实时事件读的那份快照；nil = 集群还没上报过
	snap *cluster.ClusterSnapshot
}

func (s contractQueryStub) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return s.snap, nil
}

func (s contractQueryStub) GetOverview(context.Context, string) (*model.ClusterOverview, error) {
	return s.overview, nil
}
func (s contractQueryStub) GetEvents(context.Context, string, model.EventQueryOpts) ([]cluster.Event, int, error) {
	return s.events, len(s.events), nil
}
func (s contractQueryStub) ListEventHistory(context.Context, string, database.EventQueryOpts) ([]*database.ClusterEvent, error) {
	return s.history, nil
}
func (s contractQueryStub) CountEventHistory(context.Context, string) (int64, error) {
	return int64(len(s.history)), nil
}

// 事件列表（实时 / 历史两个来源同一形状）
func TestEventList_MatchesSpec(t *testing.T) {
	const path = "/api/v2/events"
	var ev cluster.Event
	contract.Fill(&ev)
	var row database.ClusterEvent
	contract.Fill(&row)
	h := NewEventHandler(contractQueryStub{events: []cluster.Event{ev}, history: []*database.ClusterEvent{&row}, snap: &cluster.ClusterSnapshot{}})

	// 历史没有「这一轮采没采到」；实时没有分页参数
	contract.AssertResponse(t, http.MethodGet, path, http.StatusOK, handlertest.Get(t, h.List, path+"?cluster_id=c1&source=history&offset=1"), "collection", "collection.state", "collection.lastSuccessAt", "collection.reason")
	contract.AssertResponse(t, http.MethodGet, path, http.StatusOK, handlertest.Get(t, h.List, path+"?cluster_id=c1"), "limit", "offset")

	empty := NewEventHandler(contractQueryStub{snap: &cluster.ClusterSnapshot{}})
	contract.AssertValid(t, http.MethodGet, path, http.StatusOK, handlertest.Get(t, empty.List, path+"?cluster_id=c1"))
	contract.AssertValid(t, http.MethodGet, path, http.StatusOK, handlertest.Get(t, empty.List, path+"?cluster_id=c1&source=history"))
}

// 实时事件带这一轮采没采到（与资源列表同一个结构）：没采到时空列表不说成没有事件；采到且为空仍是采到；集群还没上报过 → 404 no_snapshot
func TestEventList_RealtimeCollection(t *testing.T) {
	const path = "/api/v2/events"
	decode := func(snap *cluster.ClusterSnapshot) model.EventListResponse {
		var out model.EventListResponse
		if err := json.Unmarshal(handlertest.Get(t, NewEventHandler(contractQueryStub{snap: snap}).List, path+"?cluster_id=c1"), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	stale := decode(&cluster.ClusterSnapshot{FetchedAt: time.Now(), StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindEvents, Unavailable: true}}})
	if stale.Collection == nil || stale.Collection.State != cluster.CollectionNotCollected || stale.Total != 0 {
		t.Errorf("没采到：%+v", stale.Collection)
	}
	ok := decode(&cluster.ClusterSnapshot{FetchedAt: time.Now(), StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindPods}}})
	if ok.Collection == nil || ok.Collection.State != cluster.CollectionCollected {
		t.Errorf("采到、没有事件：%+v", ok.Collection)
	}
	rec := httptest.NewRecorder()
	NewEventHandler(contractQueryStub{}).List(rec, httptest.NewRequest(http.MethodGet, path+"?cluster_id=c1", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"no_snapshot"`) {
		t.Errorf("还没上报过：%d %s", rec.Code, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, path, rec.Code, rec.Body.Bytes())
}
