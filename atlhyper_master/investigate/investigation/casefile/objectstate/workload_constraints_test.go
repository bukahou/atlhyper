package objectstate

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
)

func TestBuildWorkloadConstraints(t *testing.T) {
	snap := casefiletest.ConstraintsSnapshot()
	cases := []struct {
		name, subject string
		want          []string
		empty         bool
	}{
		{"Deployment：副本数、Recreate、单节点独占的卷", "shop/deployment/checkout", []string{
			"Deployment shop/checkout：期望 1 个副本（现在就绪 1）", "更新策略 Recreate：先停掉全部旧 Pod 再起新的",
			"所有副本共用的卷 checkout-data：访问模式 ReadWriteOnce（同一时刻只能挂在一个节点上"}, false},
		{"Pod 取它所属的 Deployment", "shop/pod/checkout-7c9-abcde", []string{"Deployment shop/checkout：期望 1 个副本"}, false},
		{"滚动更新带参数；快照里没有的 PVC 写明读不到", "shop/deployment/gateway", []string{
			"期望 3 个副本（现在就绪 2）", "RollingUpdate（maxSurge 25%，maxUnavailable 0）", "卷 gone：快照里没有这个 PVC，访问模式读不到"}, false},
		{"StatefulSet：分批与每个副本各一个卷", "shop/statefulset/db", []string{
			"StatefulSet shop/db：期望 2 个副本", "序号小于 1 的不换", "OrderedReady", "每个副本各一个卷 pgdata：访问模式 ReadWriteOncePod（同一时刻只能被一个 Pod 挂载）"}, false},
		{"对象不在快照里", "shop/deployment/missing", []string{"不在现在的快照里"}, false},
		{"不是这几类：不写", "shop/service/checkout", nil, true},
		{"没有属主的 Pod：不写", "shop/pod/bare", nil, true},
	}
	for _, c := range cases {
		got := BuildWorkloadConstraints(snap, c.subject)
		if c.empty != (got == "") {
			t.Errorf("%s：%q", c.name, got)
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s：缺「%s」\n%s", c.name, w, got)
			}
		}
	}
	if got := BuildWorkloadConstraints(nil, "shop/deployment/checkout"); !strings.Contains(got, "集群快照拿不到") {
		t.Errorf("快照拿不到时写明：%q", got)
	}
	if strings.Contains(BuildWorkloadConstraints(snap, "shop/deployment/checkout"), "checkout-cfg") {
		t.Error("只写 PVC，不写别的卷")
	}
}
