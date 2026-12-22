package enricher

import (
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/database"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

func int32p(v int32) *int32 { return &v }

// 单副本、Recreate、挂一个单节点独占的卷的 Deployment，与它的 Pod
func constraintsSnapshot() *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		Deployments: []cluster.Deployment{{
			Summary:  cluster.DeploymentSummary{Namespace: "shop", Name: "checkout", Replicas: 1, Ready: 1, Strategy: "Recreate"},
			Spec:     cluster.DeploymentSpec{Replicas: int32p(1), Strategy: &cluster.DeploymentStrategy{Type: "Recreate"}},
			Template: cluster.PodTemplate{Volumes: []cluster.VolumeSpec{{Name: "data", Type: "PVC", Source: "checkout-data"}, {Name: "cfg", Type: "ConfigMap", Source: "checkout-cfg"}}},
		}, {
			Summary:  cluster.DeploymentSummary{Namespace: "shop", Name: "gateway", Replicas: 3, Ready: 2},
			Spec:     cluster.DeploymentSpec{Replicas: int32p(3), Strategy: &cluster.DeploymentStrategy{Type: "RollingUpdate", RollingUpdate: &cluster.RollingUpdateStrategy{MaxSurge: "25%", MaxUnavailable: "0"}}},
			Template: cluster.PodTemplate{Volumes: []cluster.VolumeSpec{{Name: "cache", Type: "PVC", Source: "gone"}}},
		}},
		StatefulSets: []cluster.StatefulSet{{
			Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "db", Replicas: 2, Ready: 2},
			Spec: cluster.StatefulSetSpec{Replicas: int32p(2), PodManagementPolicy: "OrderedReady",
				UpdateStrategy:       &cluster.UpdateStrategy{Type: "RollingUpdate", Partition: int32p(1)},
				VolumeClaimTemplates: []cluster.VolumeClaimTemplate{{Name: "pgdata", AccessModes: []string{"ReadWriteOncePod"}}}},
		}},
		PersistentVolumeClaims: []cluster.PersistentVolumeClaim{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "checkout-data"}, AccessModes: []string{"ReadWriteOnce"}}},
		ReplicaSets:            []cluster.ReplicaSet{{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "checkout-7c9", OwnerKind: "Deployment", OwnerName: "checkout"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-7c9-abcde", OwnerKind: "ReplicaSet", OwnerName: "checkout-7c9"}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "bare"}}},
	}
}

func TestBuildWorkloadConstraints(t *testing.T) {
	snap := constraintsSnapshot()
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
		got := buildWorkloadConstraints(snap, c.subject)
		if c.empty != (got == "") {
			t.Errorf("%s：%q", c.name, got)
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s：缺「%s」\n%s", c.name, w, got)
			}
		}
	}
	if got := buildWorkloadConstraints(nil, "shop/deployment/checkout"); !strings.Contains(got, "集群快照拿不到") {
		t.Errorf("快照拿不到时写明：%q", got)
	}
	if strings.Contains(buildWorkloadConstraints(snap, "shop/deployment/checkout"), "checkout-cfg") {
		t.Error("只写 PVC，不写别的卷")
	}
}

// 现有配置随调查上下文（消息）给模型，带对照的做法；系统提示词逐字不变
func TestWorkloadConstraints_InIncidentContextNotSystemPrompt(t *testing.T) {
	inc := &database.AIOpsIncident{ID: "inc-a", ClusterID: "cluster-a", State: "incident", Severity: "high",
		Subject: "shop/deployment/checkout", RootCause: "shop/pod/checkout-7c9-abcde"}
	ev := &incidentEvidence{incident: inc, snapshot: constraintsSnapshot()}
	user := prompts.BuildAnalysisUserPrompt(ev.promptContext(0))
	for _, w := range []string{"## 改动前要对照的现有配置（集群快照）", "期望 1 个副本", "ReadWriteOnce", "与应用允不允许几个实例同时写入是两件事"} {
		if !strings.Contains(user, w) {
			t.Errorf("调查上下文里缺「%s」", w)
		}
	}
	system := prompts.BuildAnalysisPrompt(8, "submit_report", prompts.CodeReading{}, nil)
	if strings.Contains(system, "改动前要对照的现有配置") || strings.Contains(system, "期望 1 个副本") {
		t.Error("现有配置只进消息，不进系统提示词")
	}
}
