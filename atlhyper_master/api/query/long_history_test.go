package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// operationsKept 接口从 at 起才有数
type operationsKept struct {
	LongHistoryReader
	at    time.Time
	asked []time.Time
}

func (o *operationsKept) OperationsFrom(_ string, from time.Time) *time.Time {
	if o.asked = append(o.asked, from); from.Before(o.at) {
		return &o.at
	}
	return nil
}

// 服务详情写明接口与调用从哪一刻起才有数，按所选时段的起点问
func TestServiceDetail_OperationsFrom(t *testing.T) {
	asOf := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	snap := renamedDetailSnap()
	kept := &operationsKept{at: asOf.Add(-7 * 24 * time.Hour)}
	q := NewQueryService(QueryServiceDeps{Store: &mockStoreForOverview{snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, LongHistory: kept})
	q.ServicesQuery.sloTargets = nil
	detail := func(days int) *model.ServiceDetailView {
		window := model.WindowBetween(asOf.Add(-time.Duration(days)*24*time.Hour), asOf)
		d, err := q.GetServiceDetail(context.Background(), "c1", "shop", "gateway-dev", &model.APMWindow{Range: &window, Services: []apm.APMService{{Name: "gateway-dev", Namespace: "shop", SpanCount: 5}}}, nil)
		if err != nil || d == nil {
			t.Fatal(d, err)
		}
		return d
	}
	if d := detail(20); d.OperationsFrom == nil || !d.OperationsFrom.Equal(kept.at) || !kept.asked[0].Equal(asOf.Add(-20*24*time.Hour)) {
		t.Errorf("看 20 天：接口从 %v 起，问的起点 %v", d.OperationsFrom, kept.asked)
	}
	if d := detail(3); d.OperationsFrom != nil {
		t.Errorf("看 3 天：%v", d.OperationsFrom)
	}
}

func TestHistoryQuery_NotWired(t *testing.T) {
	q := NewHistoryQuery(nil)
	if _, err := q.MachineHistory(context.Background(), "c1", "node-1", time.Time{}, time.Time{}); err == nil {
		t.Error("机器：没有接上要说出来")
	}
	if _, err := q.ServiceHistory(context.Background(), "c1", "checkout", apm.ServiceScope{}, time.Time{}, time.Time{}); err == nil {
		t.Error("服务：没有接上要说出来")
	}
}
