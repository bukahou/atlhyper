package gateway

import (
	"net/http"

	adminHandler "AtlHyper/atlhyper_master/api/gateway/handler/admin"
	k8sHandler "AtlHyper/atlhyper_master/api/gateway/handler/k8s"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/model/cluster"
)

// registerResourceRoutes K8s 资源：集群、列表与详情、事件、搜索、对工作负载与节点的操作。
// 只看状态与形状的 0 级；Secret 的清单与详情 2 级、内容 3 级；写与敏感读一律审计，含权限不足的失败尝试
func (r *Router) registerResourceRoutes() {
	clusterH := k8sHandler.NewClusterHandler(r.service)
	eventH := k8sHandler.NewEventHandler(r.service)
	opsH := k8sHandler.NewOpsHandler(r.service, r.service)
	podH := k8sHandler.NewPodHandler(r.service)
	namespaceH := k8sHandler.NewNamespaceHandler(r.service)
	commandH := adminHandler.NewCommandHandler(r.service)
	for pattern, h := range map[string]http.HandlerFunc{
		"/api/v2/clusters": clusterH.List,
		// 资源列表
		"/api/v2/pods":             podH.List,
		"/api/v2/pods/on-node":     podH.OnNode, // 节点详情的 Pod 表
		"/api/v2/deployments":      k8sHandler.ListHandler(r.service, cluster.StaleKindDeployments),
		"/api/v2/daemonsets":       k8sHandler.ListHandler(r.service, cluster.StaleKindDaemonSets),
		"/api/v2/statefulsets":     k8sHandler.ListHandler(r.service, cluster.StaleKindStatefulSets),
		"/api/v2/services":         k8sHandler.ListHandler(r.service, cluster.StaleKindServices),
		"/api/v2/ingresses":        k8sHandler.ListHandler(r.service, cluster.StaleKindIngresses),
		"/api/v2/jobs":             k8sHandler.ListHandler(r.service, cluster.StaleKindJobs),
		"/api/v2/cronjobs":         k8sHandler.ListHandler(r.service, cluster.StaleKindCronJobs),
		"/api/v2/pvs":              k8sHandler.ListHandler(r.service, cluster.StaleKindPersistentVolumes),
		"/api/v2/pvcs":             k8sHandler.ListHandler(r.service, cluster.StaleKindPersistentVolumeClaims),
		"/api/v2/network-policies": k8sHandler.ListHandler(r.service, cluster.StaleKindNetworkPolicies),
		"/api/v2/hpas":             k8sHandler.ListHandler(r.service, cluster.StaleKindHPAs),
		"/api/v2/httproutes":       k8sHandler.ListHandler(r.service, cluster.StaleKindHTTPRoutes),
		"/api/v2/gateways":         k8sHandler.ListHandler(r.service, cluster.StaleKindGateways),
		"/api/v2/resource-quotas":  k8sHandler.ListHandler(r.service, cluster.StaleKindResourceQuotas),
		"/api/v2/limit-ranges":     k8sHandler.ListHandler(r.service, cluster.StaleKindLimitRanges),
		"/api/v2/service-accounts": k8sHandler.ListHandler(r.service, cluster.StaleKindServiceAccounts),
		"/api/v2/configmaps":       k8sHandler.ListHandler(r.service, cluster.StaleKindConfigMaps), // 仅列表（名字与键数），详情见 2 级
		"/api/v2/namespaces":       namespaceH.List,
		// 资源抽屉：单个对象的详情（各类一个接口）
		"/api/v2/deployments/detail":      k8sHandler.DetailHandler(r.service, true, cluster.StaleKindDeployments, r.service.GetDeploymentDetail),
		"/api/v2/statefulsets/detail":     k8sHandler.DetailHandler(r.service, true, cluster.StaleKindStatefulSets, r.service.GetStatefulSetDetail),
		"/api/v2/daemonsets/detail":       k8sHandler.DetailHandler(r.service, true, cluster.StaleKindDaemonSets, r.service.GetDaemonSetDetail),
		"/api/v2/jobs/detail":             k8sHandler.DetailHandler(r.service, true, cluster.StaleKindJobs, r.service.GetJobDetail),
		"/api/v2/cronjobs/detail":         k8sHandler.DetailHandler(r.service, true, cluster.StaleKindCronJobs, r.service.GetCronJobDetail),
		"/api/v2/pods/detail":             k8sHandler.DetailHandler(r.service, true, cluster.StaleKindPods, r.service.GetPodDetail),
		"/api/v2/services/detail":         k8sHandler.DetailHandler(r.service, true, cluster.StaleKindServices, r.service.GetK8sServiceDetail),
		"/api/v2/ingresses/detail":        k8sHandler.DetailHandler(r.service, true, cluster.StaleKindIngresses, r.service.GetIngressDetail),
		"/api/v2/network-policies/detail": k8sHandler.DetailHandler(r.service, true, cluster.StaleKindNetworkPolicies, r.service.GetNetworkPolicyDetail),
		"/api/v2/pvs/detail":              k8sHandler.DetailHandler(r.service, false, cluster.StaleKindPersistentVolumes, r.service.GetPVDetail),
		"/api/v2/pvcs/detail":             k8sHandler.DetailHandler(r.service, true, cluster.StaleKindPersistentVolumeClaims, r.service.GetPVCDetail),
		"/api/v2/configmaps/detail":       k8sHandler.DetailHandler(r.service, true, cluster.StaleKindConfigMaps, r.service.GetConfigMapDetail), // 键与谁在用；内容另走 2 级
		"/api/v2/service-accounts/detail": k8sHandler.DetailHandler(r.service, true, cluster.StaleKindServiceAccounts, r.service.GetServiceAccountDetail),
		"/api/v2/resource-quotas/detail":  k8sHandler.DetailHandler(r.service, true, cluster.StaleKindResourceQuotas, r.service.GetResourceQuotaDetail),
		"/api/v2/limit-ranges/detail":     k8sHandler.DetailHandler(r.service, true, cluster.StaleKindLimitRanges, r.service.GetLimitRangeDetail),
		"/api/v2/namespaces/detail":       k8sHandler.DetailHandler(r.service, false, cluster.StaleKindNamespaces, r.service.GetNamespaceDetail),
	} {
		// 统一套 env 字面值裁剪：无 workload.env.read 时剥掉任意层级 envs[].value
		r.route(mGet, pClusterRead, pattern, middleware.RedactEnvValues(middleware.PermWorkloadEnvRead, h))
	}
	r.route(mGet, pEventsRead, "/api/v2/events", eventH.List)
	r.route(mGet, pEventsRead, "/api/v2/events/by-resource", eventH.ListByResource)
	r.route(mGet, pCommandsRead, "/api/v2/commands/{id}", commandH.GetStatus)
	r.route(mGet, pSecretRead, "/api/v2/secrets", k8sHandler.ListHandler(r.service, cluster.StaleKindSecrets))
	r.route(mGet, pSecretRead, "/api/v2/secrets/detail", k8sHandler.DetailHandler(r.service, true, cluster.StaleKindSecrets, r.service.GetSecretDetail)) // 同 Secret 清单：2 级
	r.routeAudited(mPost, pSecretRead, "/api/v2/ops/configmaps/data", "read", "configmap", opsH.ConfigMapData)
	r.routeAudited(mPost, pSecretContent, "/api/v2/ops/secrets/data", "read", "secret", opsH.SecretData)
	r.routeAudited(mPost, pPodLogsRead, "/api/v2/ops/pods/logs", "read", "pod", opsH.PodLogs)
	r.route(mGet, pClusterOperate, "/api/v2/ops/preview", k8sHandler.NewOpsPreviewHandler(r.service).Get) // 只读：弹窗里的事实与提醒
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/pods/restart", "execute", "pod", opsH.PodRestart)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/deployments/scale", "execute", "deployment", opsH.DeploymentScale)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/deployments/restart", "execute", "deployment", opsH.DeploymentRestart)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/statefulsets/restart", "execute", "statefulset", opsH.StatefulSetRestart)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/daemonsets/restart", "execute", "daemonset", opsH.DaemonSetRestart)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/deployments/image", "execute", "deployment", opsH.DeploymentImage)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/nodes/cordon", "execute", "node", opsH.NodeCordon)
	r.routeAudited(mPost, pClusterOperate, "/api/v2/ops/nodes/uncordon", "execute", "node", opsH.NodeUncordon)
	r.route(mGet, pClusterRead, "/api/v2/resources/counts", k8sHandler.NewResourceCountsHandler(r.service).Get)
	r.route(mGet, pClusterRead, "/api/v2/search", k8sHandler.NewSearchHandler(r.service).Search)
}
