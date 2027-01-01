// 各类 K8s 对象的列表接口：一类一行（从快照取哪一段、怎么转成列表项），共用一个处理函数
package k8s

import (
	"context"
	"net/http"
	"time"

	"AtlHyper/atlhyper_master/api/convert"
	"AtlHyper/atlhyper_master/api/gateway/handler"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/changes/record"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/common/logger"
	"AtlHyper/model/cluster"
)

var log = logger.Module("K8sHandler")

type snapshot = cluster.ClusterSnapshot

// listQuery 一次列表请求：取到的那一份快照、要哪个命名空间（空 = 全部）
type listQuery struct {
	clusterID, namespace string
	snap                 *snapshot
	changes              service.QueryChanges
}

// listItems 取出这一类的列表项与个数
type listItems func(ctx context.Context, q listQuery) (items any, total int)

// kindLists 按采集器类别名（cluster.StaleKind*）登记。Pod（排序、分页，pod.go）与命名空间（另带 Pod 个数的采集情况，namespace.go）不在这里
var kindLists = map[string]listItems{
	// 工作负载
	cluster.StaleKindDeployments:  rolledOut(func(s *snapshot) []cluster.Deployment { return s.Deployments }, (*cluster.Deployment).GetNamespace, convert.DeploymentItemsAt),
	cluster.StaleKindStatefulSets: rolledOut(func(s *snapshot) []cluster.StatefulSet { return s.StatefulSets }, (*cluster.StatefulSet).GetNamespace, convert.StatefulSetItemsAt),
	cluster.StaleKindDaemonSets:   rolledOut(func(s *snapshot) []cluster.DaemonSet { return s.DaemonSets }, (*cluster.DaemonSet).GetNamespace, convert.DaemonSetItemsAt),
	cluster.StaleKindJobs:         converted(func(s *snapshot) []cluster.Job { return s.Jobs }, jobNamespace, convert.JobItems),
	cluster.StaleKindCronJobs:     cronJobList,
	cluster.StaleKindHPAs:         converted(func(s *snapshot) []cluster.HorizontalPodAutoscaler { return s.HPAs }, func(h *cluster.HorizontalPodAutoscaler) string { return h.Namespace }, convert.HPAItems),
	// 网络
	cluster.StaleKindServices:        serviceList,
	cluster.StaleKindIngresses:       ingressList,
	cluster.StaleKindHTTPRoutes:      converted(func(s *snapshot) []cluster.HTTPRoute { return s.HTTPRoutes }, func(r *cluster.HTTPRoute) string { return r.Namespace }, convert.HTTPRouteItems),
	cluster.StaleKindGateways:        converted(func(s *snapshot) []cluster.Gateway { return s.Gateways }, func(g *cluster.Gateway) string { return g.Namespace }, convert.GatewayItems),
	cluster.StaleKindNetworkPolicies: converted(func(s *snapshot) []cluster.NetworkPolicy { return s.NetworkPolicies }, func(p *cluster.NetworkPolicy) string { return p.Namespace }, convert.NetworkPolicyItems),
	// 存储（PV 是集群级的，不看命名空间）
	cluster.StaleKindPersistentVolumes:      converted(func(s *snapshot) []cluster.PersistentVolume { return s.PersistentVolumes }, nil, convert.PVItems),
	cluster.StaleKindPersistentVolumeClaims: converted(func(s *snapshot) []cluster.PersistentVolumeClaim { return s.PersistentVolumeClaims }, func(p *cluster.PersistentVolumeClaim) string { return p.Namespace }, convert.PVCItems),
	// 配置与限额
	cluster.StaleKindConfigMaps:      converted(func(s *snapshot) []cluster.ConfigMap { return s.ConfigMaps }, func(c *cluster.ConfigMap) string { return c.Namespace }, shownConfigMaps),
	cluster.StaleKindSecrets:         converted(func(s *snapshot) []cluster.Secret { return s.Secrets }, func(c *cluster.Secret) string { return c.Namespace }, shownSecrets),
	cluster.StaleKindServiceAccounts: converted(func(s *snapshot) []cluster.ServiceAccount { return s.ServiceAccounts }, func(a *cluster.ServiceAccount) string { return a.Namespace }, convert.ServiceAccountItems),
	cluster.StaleKindResourceQuotas:  converted(func(s *snapshot) []cluster.ResourceQuota { return s.ResourceQuotas }, func(q *cluster.ResourceQuota) string { return q.Namespace }, convert.ResourceQuotaItems),
	cluster.StaleKindLimitRanges:     converted(func(s *snapshot) []cluster.LimitRange { return s.LimitRanges }, func(l *cluster.LimitRange) string { return l.Namespace }, convert.LimitRangeItems),
}

// ListHandler 一类对象的列表接口：GET /api/v2/{kind}?cluster_id=&namespace=。staleKind 是这一类的采集器类别名；没登记的在注册路由时就报出来
func ListHandler(svc interface {
	snapshotReader
	service.QueryChanges
}, staleKind string) http.HandlerFunc {
	list, ok := kindLists[staleKind]
	if !ok {
		panic("没有登记这一类的列表：" + staleKind)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			handler.WriteError(w, http.StatusMethodNotAllowed, "Method not allowed")
			return
		}
		clusterID := r.URL.Query().Get("cluster_id")
		if clusterID == "" {
			handler.WriteViewError(w, http.StatusBadRequest, handler.CodeInvalidParams, "cluster_id is required")
			return
		}
		snap, ok := requireSnapshot(w, r, svc, clusterID)
		if !ok {
			return
		}
		items, total := list(r.Context(), listQuery{clusterID: clusterID, namespace: r.URL.Query().Get("namespace"), snap: snap, changes: svc})
		writeList(w, snap, staleKind, items, total)
	}
}

// converted 从快照取一段、留下要的命名空间、转成列表项；namespaceOf 为 nil = 集群级的类，不按命名空间挑
func converted[S, I any](from func(*snapshot) []S, namespaceOf func(*S) string, toItems func([]S) []I) listItems {
	return func(_ context.Context, q listQuery) (any, int) {
		items := toItems(inNamespace(from(q.snap), q.namespace, namespaceOf))
		return items, len(items)
	}
}

// rolledOut 同 converted，另带变更记录里每个对象最近一次发布的时间
func rolledOut[S, I any](from func(*snapshot) []S, namespaceOf func(*S) string, toItems func([]S, map[string]time.Time) []I) listItems {
	return func(ctx context.Context, q listQuery) (any, int) {
		latest := latestRollouts(ctx, q.changes, q.clusterID)
		items := toItems(inNamespace(from(q.snap), q.namespace, namespaceOf), latest)
		return items, len(items)
	}
}

// inNamespace 只留某个命名空间的（namespace 为空或 namespaceOf 为 nil = 全部）；结果总是另一份、不是 nil，改它不动快照
func inNamespace[S any](objects []S, namespace string, namespaceOf func(*S) string) []S {
	out := make([]S, 0, len(objects))
	for i := range objects {
		if namespace == "" || namespaceOf == nil || namespaceOf(&objects[i]) == namespace {
			out = append(out, objects[i])
		}
	}
	return out
}

func jobNamespace(j *cluster.Job) string { return j.Namespace }

// cronJobList 最近一次跑的情况要看它创建的 Job
func cronJobList(_ context.Context, q listQuery) (any, int) {
	cronJobs := inNamespace(q.snap.CronJobs, q.namespace, func(c *cluster.CronJob) string { return c.Namespace })
	items := convert.CronJobItemsWithJobs(cronJobs, inNamespace(q.snap.Jobs, q.namespace, jobNamespace))
	return items, len(items)
}

func serviceList(_ context.Context, q listQuery) (any, int) {
	items := convert.ServiceItems(servicesWithBackends(q))
	return items, len(items)
}

// ingressList 每行指向的 Service（同一命名空间）在不在、有没有就绪的 Pod 要看 Service
func ingressList(_ context.Context, q listQuery) (any, int) {
	items := convert.IngressItems(inNamespace(q.snap.Ingresses, q.namespace, (*cluster.Ingress).GetNamespace), servicesWithBackends(q))
	return items, len(items)
}

func servicesWithBackends(q listQuery) []cluster.Service {
	return serviceresolve.Of(q.snap).WithBackends(inNamespace(q.snap.Services, q.namespace, (*cluster.Service).GetNamespace))
}

// shownConfigMaps 去掉字段管理者（只给 Master 判变更来源用，不对外）与每个键的大小（详情里给）；改的是 inNamespace 给的那一份
func shownConfigMaps(configMaps []cluster.ConfigMap) []cluster.ConfigMap {
	for i := range configMaps {
		configMaps[i].FieldManagers, configMaps[i].KeySizes, configMaps[i].BinaryKeys = nil, nil, nil
	}
	return configMaps
}

// shownSecrets 去掉字段管理者（只给 Master 判变更来源用，不对外）；改的是 inNamespace 给的那一份
func shownSecrets(secrets []cluster.Secret) []cluster.Secret {
	for i := range secrets {
		secrets[i].FieldManagers = nil
	}
	return secrets
}

// latestRollouts 变更记录里每个工作负载最近一次发布的时间；读不到时留日志、返回 nil，
// 列表照常返回（上次更新退回到各自的创建时间）
func latestRollouts(ctx context.Context, changes service.QueryChanges, clusterID string) map[string]time.Time {
	latest, err := changes.LatestChangeAt(ctx, clusterID, record.KindRollout)
	if err != nil {
		log.Warn("读不到最近一次发布的时间，上次更新退回到创建时间", "cluster", clusterID, "err", err)
		return nil
	}
	return latest
}
