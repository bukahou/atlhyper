package casefiletest

import (
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

func int32p(v int32) *int32 { return &v }

// ConstraintsSnapshot 单副本、Recreate、挂一个单节点独占的卷的 Deployment，与它的 Pod
func ConstraintsSnapshot() *cluster.ClusterSnapshot {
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
		PersistentVolumeClaims: []cluster.PersistentVolumeClaim{{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: "checkout-data"}, AccessModes: []string{"ReadWriteOnce"}}},
		ReplicaSets:            []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: "checkout-7c9", OwnerKind: "Deployment", OwnerName: "checkout"}}},
		Pods: []cluster.Pod{{Summary: cluster.PodSummary{Namespace: "shop", Name: "checkout-7c9-abcde", OwnerKind: "ReplicaSet", OwnerName: "checkout-7c9"}},
			{Summary: cluster.PodSummary{Namespace: "shop", Name: "bare"}}},
	}
}
