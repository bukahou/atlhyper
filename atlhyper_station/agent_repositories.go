// agent_repositories.go 各类 K8s 资源的仓库。

package atlhyper_station

import (
	k8srepo "AtlHyper/atlhyper_station/repository/k8s"
	sdkpkg "AtlHyper/atlhyper_station/sdk"
	snapshotsvc "AtlHyper/atlhyper_station/service/snapshot"
)

// newKindRepositories 快照里的各类 K8s 资源，一类一个仓库
func newKindRepositories(client sdkpkg.K8sClient) snapshotsvc.KindRepositories {
	return snapshotsvc.KindRepositories{
		Pods:                   k8srepo.NewPodRepository(client),
		Nodes:                  k8srepo.NewNodeRepository(client),
		Deployments:            k8srepo.NewDeploymentRepository(client),
		StatefulSets:           k8srepo.NewStatefulSetRepository(client),
		DaemonSets:             k8srepo.NewDaemonSetRepository(client),
		ReplicaSets:            k8srepo.NewReplicaSetRepository(client),
		Services:               k8srepo.NewServiceRepository(client),
		Ingresses:              k8srepo.NewIngressRepository(client),
		ConfigMaps:             k8srepo.NewConfigMapRepository(client),
		Secrets:                k8srepo.NewSecretRepository(client),
		Namespaces:             k8srepo.NewNamespaceRepository(client),
		Events:                 k8srepo.NewEventRepository(client),
		Jobs:                   k8srepo.NewJobRepository(client),
		CronJobs:               k8srepo.NewCronJobRepository(client),
		PersistentVolumes:      k8srepo.NewPersistentVolumeRepository(client),
		PersistentVolumeClaims: k8srepo.NewPersistentVolumeClaimRepository(client),
		ResourceQuotas:         k8srepo.NewResourceQuotaRepository(client),
		LimitRanges:            k8srepo.NewLimitRangeRepository(client),
		NetworkPolicies:        k8srepo.NewNetworkPolicyRepository(client),
		ServiceAccounts:        k8srepo.NewServiceAccountRepository(client),
	}
}
