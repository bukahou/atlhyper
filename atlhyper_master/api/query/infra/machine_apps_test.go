package infra

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
	"AtlHyper/model/machine"
)

// 机器页：这台上跑着的服务（闲着的不写成 0），往哪里送（没有选、还没装上的不写），丢了多少
func TestMachineApps(t *testing.T) {
	at := machineNow
	ledger, stock := apm.ServiceRef{Namespace: "_outside.shop", Name: "ledger", Environment: "prod"}, apm.ServiceRef{Namespace: "_outside", Name: "stock"}
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		APMServices: []apm.APMService{{Namespace: ledger.Namespace, Name: ledger.Name, Environment: "prod", RPS: 2, SuccessRate: 0.75, P95Ms: 40, Machines: []string{"docker-01", "docker-02"}},
			{Namespace: "shop", Name: "ledger", Environment: "prod", RPS: 99}},
		OutsideServices: []cluster.OutsideService{{ServiceRef: stock, Machines: []string{"docker-01"}, LastSeen: at.Add(-time.Hour)}, {ServiceRef: ledger, Machines: []string{"docker-01", "docker-02"}, LastSeen: at},
			{ServiceRef: apm.ServiceRef{Namespace: "_outside", Name: "old"}, Machines: []string{"docker-01"}, LastSeen: at.Add(-25 * time.Hour)}, {ServiceRef: apm.ServiceRef{Namespace: "_outside", Name: "elsewhere"}, Machines: []string{"docker-02"}, LastSeen: at}},
	}}
	m := machines.Machine{Name: "docker-01", Collect: machines.Collect{Apps: true}, Installed: &machines.Installed{Apps: machines.ReadOK, AppsHTTP: 4318, AppsGRPC: 4317, AppsDocker: "172.17.0.1"}}
	got := machineApps(m, snap, []machine.AppDrop{{Machine: "docker-01", Kind: machine.AppTraces, Items: 3, Bytes: 9, LastAt: at}}, at)
	if len(got.Services) != 2 {
		t.Fatalf("%+v", got.Services)
	}
	if s := got.Services[0]; s.Name != "ledger" || !s.Traced || s.RPS != 2 || s.ErrorPct != 25 || len(s.AlsoOn) != 1 || s.AlsoOn[0] != "docker-02" {
		t.Errorf("%+v", s)
	}
	if s := got.Services[1]; s.Name != "stock" || s.Traced || s.RPS != 0 || len(s.AlsoOn) != 0 {
		t.Errorf("闲着的：%+v", s)
	}
	if r := got.Receiver; r == nil || r.HTTPPort != 4318 || r.GRPCPort != 4317 || r.DockerAddress != "172.17.0.1" {
		t.Errorf("%+v", r)
	}
	if len(got.Drops) != 1 || got.Drops[0].BytesPerMinute != machine.MaxAppTraceBytesPerMinute || got.SpansPerMinute != 10000 {
		t.Errorf("%+v，每分钟约 %d 段", got.Drops, got.SpansPerMinute)
	}
	m.Collect.Apps = false
	if got := machineApps(m, nil, nil, at); got.Receiver != nil || got.Services == nil || got.Drops == nil {
		t.Errorf("没有选：%+v", got)
	}
}
