package cluster

import (
	"testing"

	model_v3 "AtlHyper/model_v3"
)

func TestPodsOwnedBy(t *testing.T) {
	s := &ClusterSnapshot{
		ReplicaSets: []ReplicaSet{
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "web-1", OwnerKind: "Deployment", OwnerName: "web"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "other-1", OwnerKind: "Deployment", OwnerName: "other"}},
		},
		Pods: []Pod{
			{Summary: PodSummary{Namespace: "shop", Name: "web-1-a", OwnerKind: "ReplicaSet", OwnerName: "web-1"}},
			{Summary: PodSummary{Namespace: "shop", Name: "other-1-a", OwnerKind: "ReplicaSet", OwnerName: "other-1"}},
			{Summary: PodSummary{Namespace: "elsewhere", Name: "web-1-b", OwnerKind: "ReplicaSet", OwnerName: "web-1"}},
			{Summary: PodSummary{Namespace: "data", Name: "db-0", OwnerKind: "StatefulSet", OwnerName: "db"}},
		},
	}
	pods, rs := s.PodsOwnedBy("shop", "Deployment", "web")
	if len(pods) != 1 || pods[0].Summary.Name != "web-1-a" || len(rs) != 1 || rs[0] != "web-1" {
		t.Errorf("Deployment 经 ReplicaSet 找，别的命名空间的不算：%v %v", pods, rs)
	}
	pods, rs = s.PodsOwnedBy("data", "StatefulSet", "db")
	if len(pods) != 1 || pods[0].Summary.Name != "db-0" || len(rs) != 0 {
		t.Errorf("StatefulSet 直接看所有者：%v %v", pods, rs)
	}
}
