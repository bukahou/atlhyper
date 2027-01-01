package query

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 按时间窗查到的覆盖快照里的那份（曲线整份换掉：按窗口查的只有这个窗口的）；没查的项沿用快照；快照本身不动
func TestWithAPMWindow(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		APMServices:   []apm.APMService{{Name: "api", Namespace: "shop", RPS: 1}},
		APMTopology:   &apm.Topology{},
		APMTimeSeries: []cluster.APMServiceTimeSeries{{ServiceName: "api", Namespace: "shop"}, {ServiceName: "web", Namespace: "shop"}},
	}}
	win := &model.APMWindow{Services: []apm.APMService{{Name: "api", Namespace: "shop", RPS: 9}}, Series: []cluster.APMServiceTimeSeries{{ServiceName: "api", Namespace: "shop", Points: []cluster.APMTimePoint{{RPS: 9}}}}}
	got := withAPMWindow(snap, win)
	if got.OTel.APMServices[0].RPS != 9 || got.OTel.APMTopology != snap.OTel.APMTopology || len(got.OTel.APMTimeSeries) != 1 || got.OTel.APMTimeSeries[0].Points[0].RPS != 9 {
		t.Errorf("覆盖：%+v", got.OTel)
	}
	if snap.OTel.APMServices[0].RPS != 1 {
		t.Error("快照本身不能被改")
	}
	if withAPMWindow(snap, nil) != snap {
		t.Error("没有窗口时原样返回")
	}
}
