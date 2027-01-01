package services

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// 服务列表、依赖图、服务详情写的起止：终点是数据的时刻。用快照的按快照采集的时刻，现查的按查的时刻，⛔ 不写成现在；
// 统计取自快照、只有曲线现查时按更早的那个
func TestServicePages_WindowEndsAtDataTime(t *testing.T) {
	fetched := time.Now().Add(-40 * time.Second).UTC().Truncate(time.Second)
	asked := fetched.Add(-6 * time.Minute)
	day := model.WindowLast(24*60, asked)
	justSeries := model.WindowLast(15, fetched.Add(30*time.Second))
	snap := &cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: fetched, OTel: &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop"}}, APMTopology: &apm.Topology{Nodes: []apm.TopologyNode{{Id: "shop/checkout", Name: "checkout", Namespace: "shop"}}}}}
	q := NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, nil)
	for name, c := range map[string]struct {
		win  *model.APMWindow
		want model.DataWindow
	}{
		"快照":           {nil, model.WindowLast(15, fetched)},
		"按时间窗现查":       {&model.APMWindow{Services: snap.OTel.APMServices, Topology: snap.OTel.APMTopology, Range: &day}, day},
		"统计取自快照、曲线刚查的": {&model.APMWindow{Range: &justSeries}, model.WindowLast(15, fetched)},
	} {
		ctx := context.Background()
		list, err := q.ListServiceRows(ctx, "c1", c.win, apm.ServiceScope{})
		if err != nil {
			t.Fatal(err)
		}
		graph, err := q.GetServiceMap(ctx, "c1", c.win)
		if err != nil {
			t.Fatal(err)
		}
		detail, err := q.GetServiceDetail(ctx, "c1", "shop", "checkout", c.win, nil)
		if err != nil {
			t.Fatal(err)
		}
		for page, got := range map[string]model.DataWindow{"列表": list.Window, "依赖图": graph.Window, "详情": detail.Window} {
			if got != c.want {
				t.Errorf("%s · %s：%+v，应为 %+v", name, page, got, c.want)
			}
		}
	}
}

// 接口统计从来没查到过：说得出是没查到；查到了、按时间窗现查了的照旧
func TestServiceDetail_OperationsUnread(t *testing.T) {
	snap := &cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: time.Now(), OTel: &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Name: "checkout", Namespace: "shop"}}, APMTopology: &apm.Topology{}}}
	q := NewServicesQuery(&querytest.MockStoreForOverview{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, nil)
	day := model.WindowLast(24*60, time.Now())
	for _, c := range []struct {
		name   string
		unread bool
		win    *model.APMWindow
		want   bool
	}{
		{"没查到", true, nil, true},
		{"查到了，只是没有接口", false, nil, false},
		{"按时间窗现查的", true, &model.APMWindow{Services: snap.OTel.APMServices, Topology: snap.OTel.APMTopology, Range: &day}, false},
	} {
		snap.OTel.StaleSignals = nil
		if c.unread {
			snap.OTel.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalAPMOperations, Unavailable: true}}
		}
		d, err := q.GetServiceDetail(t.Context(), "c1", "shop", "checkout", c.win, nil)
		if err != nil || d == nil || d.OperationsUnread != c.want {
			t.Errorf("%s：%v，应为 %v（%v）", c.name, d != nil && d.OperationsUnread, c.want, err)
		}
	}
}
