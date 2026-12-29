// agent_repositories.go 各类 K8s 资源的仓库。

package atlhyper_agent_v2

import (
	"AtlHyper/atlhyper_agent_v2/repository"
	k8srepo "AtlHyper/atlhyper_agent_v2/repository/k8s"
	sdkpkg "AtlHyper/atlhyper_agent_v2/sdk"
)

// repositories 聚合所有 Repository 实例
// 用于简化依赖传递
type repositories struct {
	pod            repository.PodRepository
	node           repository.NodeRepository
	deployment     repository.DeploymentRepository
	statefulSet    repository.StatefulSetRepository
	daemonSet      repository.DaemonSetRepository
	replicaSet     repository.ReplicaSetRepository
	service        repository.ServiceRepository
	ingress        repository.IngressRepository
	configMap      repository.ConfigMapRepository
	secret         repository.SecretRepository
	namespace      repository.NamespaceRepository
	event          repository.EventRepository
	job            repository.JobRepository
	cronJob        repository.CronJobRepository
	pv             repository.PersistentVolumeRepository
	pvc            repository.PersistentVolumeClaimRepository
	resourceQuota  repository.ResourceQuotaRepository
	limitRange     repository.LimitRangeRepository
	networkPolicy  repository.NetworkPolicyRepository
	serviceAccount repository.ServiceAccountRepository
	generic        repository.GenericRepository
}

// initRepositories 初始化所有 Repository
// 每个 Repository 封装对应 K8s 资源的 CRUD 操作
func initRepositories(client sdkpkg.K8sClient) *repositories {
	return &repositories{
		pod:            k8srepo.NewPodRepository(client),
		node:           k8srepo.NewNodeRepository(client),
		deployment:     k8srepo.NewDeploymentRepository(client),
		statefulSet:    k8srepo.NewStatefulSetRepository(client),
		daemonSet:      k8srepo.NewDaemonSetRepository(client),
		replicaSet:     k8srepo.NewReplicaSetRepository(client),
		service:        k8srepo.NewServiceRepository(client),
		ingress:        k8srepo.NewIngressRepository(client),
		configMap:      k8srepo.NewConfigMapRepository(client),
		secret:         k8srepo.NewSecretRepository(client),
		namespace:      k8srepo.NewNamespaceRepository(client),
		event:          k8srepo.NewEventRepository(client),
		job:            k8srepo.NewJobRepository(client),
		cronJob:        k8srepo.NewCronJobRepository(client),
		pv:             k8srepo.NewPersistentVolumeRepository(client),
		pvc:            k8srepo.NewPersistentVolumeClaimRepository(client),
		resourceQuota:  k8srepo.NewResourceQuotaRepository(client),
		limitRange:     k8srepo.NewLimitRangeRepository(client),
		networkPolicy:  k8srepo.NewNetworkPolicyRepository(client),
		serviceAccount: k8srepo.NewServiceAccountRepository(client),
		generic:        k8srepo.NewGenericRepository(client),
	}
}
