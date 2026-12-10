package cluster

import (
	"reflect"
	"testing"

	model_v3 "AtlHyper/model_v3"
)

func ownerTestSnapshot() *ClusterSnapshot {
	pod := func(name, kind, owner string) Pod {
		return Pod{Summary: PodSummary{Namespace: "shop", Name: name, OwnerKind: kind, OwnerName: owner}}
	}
	return &ClusterSnapshot{
		Pods: []Pod{
			pod("web-7c9-abc", "ReplicaSet", "web-7c9"),
			pod("orphan-rs-1", "ReplicaSet", "orphan-rs"),
			pod("cache-0", "StatefulSet", "cache"),
			pod("agent-x1", "DaemonSet", "agent"),
			pod("backup-123-p", "Job", "backup-123"),
			pod("once-p", "Job", "once"),
			pod("store-0", "StoreCluster", "store-0"),
			pod("bare", "", ""),
		},
		ReplicaSets: []ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "web-7c9", OwnerKind: "Deployment", OwnerName: "web"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "orphan-rs"}},
		},
		Jobs: []Job{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "backup-123", OwnerKind: "CronJob", OwnerName: "backup"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "once"}},
		},
	}
}

// Pod 的属主链按快照往上走：ReplicaSet → Deployment、Job → CronJob；自定义资源只有直接属主
func TestPodOwnerChain(t *testing.T) {
	snap := ownerTestSnapshot()
	cases := []struct {
		pod  string
		want []OwnerRef
	}{
		{"web-7c9-abc", []OwnerRef{{"ReplicaSet", "web-7c9"}, {"Deployment", "web"}}},
		{"orphan-rs-1", []OwnerRef{{"ReplicaSet", "orphan-rs"}}},
		{"cache-0", []OwnerRef{{"StatefulSet", "cache"}}},
		{"agent-x1", []OwnerRef{{"DaemonSet", "agent"}}},
		{"backup-123-p", []OwnerRef{{"Job", "backup-123"}, {"CronJob", "backup"}}},
		{"once-p", []OwnerRef{{"Job", "once"}}},
		{"store-0", []OwnerRef{{"StoreCluster", "store-0"}}},
		{"bare", nil},
	}
	for _, c := range cases {
		got, found := snap.PodOwnerChain("shop", c.pod)
		if !found || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s：%v %v，要 %v", c.pod, got, found, c.want)
		}
	}
	if _, found := snap.PodOwnerChain("shop", "nope"); found {
		t.Error("没有的 Pod 应为没找到")
	}
}

func TestIsBuiltinKind(t *testing.T) {
	for _, k := range []string{"ReplicaSet", "Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob", "ReplicationController", "Node"} {
		if !IsBuiltinKind(k) {
			t.Errorf("%s 是内置类型", k)
		}
	}
	if IsBuiltinKind("StoreCluster") {
		t.Error("StoreCluster 是自定义资源")
	}
}
