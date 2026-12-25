package alertcond

import (
	"context"
	"reflect"
	"testing"

	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// 新建条件「看哪个服务」的选项：链路里的服务名（条件按它读数），带它背后的工作负载；最近一小时曲线里还有、
// 现在没请求的也列；按命名空间、名字排、不重复
func TestConditionList_ServiceOptions(t *testing.T) {
	h := newHarness(t)
	sel := map[string]string{"app": "gw"}
	h.snaps.snap = &cluster.ClusterSnapshot{
		Services:    []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: sel}},
		Pods:        []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "gateway-abc-1", OwnerKind: "ReplicaSet", OwnerName: "gateway-abc"}, Labels: sel}},
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway"}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: modelv3.CommonMeta{Namespace: "shop", Name: "gateway-abc", OwnerKind: "Deployment", OwnerName: "gateway"}}},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{{Name: "gateway-dev", Namespace: "shop", Workload: "gateway"}, {Name: "billing", Namespace: "acct"}},
			APMTimeSeries: []cluster.APMServiceTimeSeries{
				{ServiceName: "gateway-dev", Namespace: "shop", Points: []cluster.APMTimePoint{{}}},
				{ServiceName: "idle", Namespace: "shop", Points: []cluster.APMTimePoint{{}}},
				{ServiceName: "gone", Namespace: "shop"},
			},
		},
	}
	list, err := h.svc.List(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, o := range list.Services {
		got = append(got, o.Namespace+"/"+o.Name+"="+o.Workload)
	}
	want := []string{"acct/billing=", "shop/gateway-dev=Deployment/gateway", "shop/idle="}
	if len(got) != len(want) {
		t.Fatalf("选项：%v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("选项 %d：%s，要 %s", i, got[i], want[i])
		}
	}
}

// 「看哪个服务」的环境选项：同一个服务两个以上环境时给（有名字的在前、未标环境排最后），只有一个环境时为空数组
// （页面不出现环境选择，与以前一样）；闲下来、只在曲线里的环境也算
func TestServiceOptions_Environments(t *testing.T) {
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{
		APMServices: []apm.APMService{
			{Namespace: "shop", Name: "checkout", Environment: "prod"},
			{Namespace: "shop", Name: "checkout", Environment: "dev"},
			{Namespace: "shop", Name: "gateway", Environment: "dev"},
			{Namespace: "shop", Name: "cart"},
		},
		APMTimeSeries: []cluster.APMServiceTimeSeries{
			{Namespace: "shop", ServiceName: "cart", Environment: "dev", Points: []cluster.APMTimePoint{{}}},
		},
	}}
	got := map[string][]string{}
	for _, o := range serviceOptions(snap) {
		got[o.Namespace+"/"+o.Name] = o.Environments
	}
	want := map[string][]string{"shop/cart": {"dev", ""}, "shop/checkout": {"dev", "prod"}, "shop/gateway": {}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}
