package cluster

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

// 调数据库的每分钟的数单独一份上报：不进给页面的拓扑，收下之后放回拓扑上；旧版 Agent 不带的照旧
func TestPackMinutes_Calls(t *testing.T) {
	at := time.Date(2000, 1, 3, 10, 0, 0, 0, time.UTC)
	topo := &apm.Topology{CallMinutesAt: at, CallMinutes: []apm.CallMinutes{{ClientCallKey: apm.ClientCallKey{Service: "orders", DBSystem: "mysql", DBName: "orders"}, From: at.Unix(), Count: []int64{3}, SumUs: []int64{9000}}}}
	otel := &OTelSnapshot{APMTopology: topo}
	otel.PackMinutes()
	raw, err := json.Marshal(otel)
	if err != nil {
		t.Fatal(err)
	}
	if page, _ := json.Marshal(topo); strings.Contains(string(page), "mysql") {
		t.Errorf("给页面的拓扑里不该有：%s", page)
	}
	var back OTelSnapshot
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	back.UnpackMinutes()
	if got := back.APMTopology; len(got.CallMinutes) != 1 || got.CallMinutes[0].DBName != "orders" || !got.CallMinutesAt.Equal(at) {
		t.Errorf("放回来：%+v", got)
	}
	old := &OTelSnapshot{APMTopology: &apm.Topology{}}
	if old.PackMinutes(); old.ServiceMinutes != nil {
		t.Errorf("没有的不带：%+v", old.ServiceMinutes)
	}
}
