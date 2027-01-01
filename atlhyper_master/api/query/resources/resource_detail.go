package resources

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/api/convert"
	"AtlHyper/atlhyper_master/changes/record"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/common/logger"
	"AtlHyper/model/cluster"
)

// latestChanges 每个对象最近一次某种变更的时间（Deployment 抽屉的「上次更新」）
type latestChanges interface {
	LatestChangeAt(ctx context.Context, clusterID, kind string) (map[string]time.Time, error)
}

var resourceDetailLog = logger.Module("ResourceDetail")

// ProbeStatusReader 外部探测各域名的状态（probes.Service 满足）：Ingress 抽屉的证书取它
type ProbeStatusReader interface {
	ProbeStatuses(ctx context.Context, clusterID string) ([]model.ProbeHostStatus, error)
}

// sloDomainLister SLO 页上有入口的域名（SLOQuery 满足）
type sloDomainLister interface {
	GetSLOAllDomains(ctx context.Context, clusterID string) ([]string, error)
}

// ResourceDetailQuery 资源抽屉：单个对象的详情（满足 service.QueryResourceDetail）。
// 对象不在快照里（或还没有快照）时返回 (nil, nil)，由网关分开说
type ResourceDetailQuery struct {
	store   datahub.Store
	changes latestChanges     // 可选：nil 时 Deployment 的「上次更新」为空
	Probes  ProbeStatusReader // 可选：nil 时 Ingress 的证书都是「探测里没有」
	// sloDomains 可选：nil 时 Ingress 不链到 SLO
	SLODomains sloDomainLister
}

// NewResourceDetailQuery 创建 ResourceDetailQuery
func NewResourceDetailQuery(store datahub.Store, changes latestChanges) *ResourceDetailQuery {
	return &ResourceDetailQuery{store: store, changes: changes}
}

func (q *ResourceDetailQuery) snapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, fmt.Errorf("读快照: %w", err)
	}
	return snap, nil
}

// GetDeploymentDetail Deployment 抽屉
func (q *ResourceDetailQuery) GetDeploymentDetail(ctx context.Context, clusterID, namespace, name string) (*model.DeploymentDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Deployments {
		d := &snap.Deployments[i]
		if d.Summary.Namespace != namespace || d.Summary.Name != name {
			continue
		}
		var updated *time.Time
		if q.changes != nil {
			latest, err := q.changes.LatestChangeAt(ctx, clusterID, record.KindRollout)
			if err != nil {
				return nil, fmt.Errorf("读最近一次发布: %w", err)
			}
			if t, ok := latest[namespace+"/deployment/"+name]; ok {
				updated = &t
			}
		}
		out := convert.DeploymentDetail(d, snap, updated, time.Now())
		return &out, nil
	}
	return nil, nil
}

// GetStatefulSetDetail StatefulSet 抽屉
func (q *ResourceDetailQuery) GetStatefulSetDetail(_ context.Context, clusterID, namespace, name string) (*model.StatefulSetDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.StatefulSets {
		if s := &snap.StatefulSets[i]; s.Summary.Namespace == namespace && s.Summary.Name == name {
			out := convert.StatefulSetDetail(s, snap, time.Now())
			return &out, nil
		}
	}
	return nil, nil
}

// GetDaemonSetDetail DaemonSet 抽屉
func (q *ResourceDetailQuery) GetDaemonSetDetail(_ context.Context, clusterID, namespace, name string) (*model.DaemonSetDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.DaemonSets {
		if d := &snap.DaemonSets[i]; d.Summary.Namespace == namespace && d.Summary.Name == name {
			out := convert.DaemonSetDetail(d, snap, time.Now())
			return &out, nil
		}
	}
	return nil, nil
}

// GetJobDetail Job 抽屉
func (q *ResourceDetailQuery) GetJobDetail(_ context.Context, clusterID, namespace, name string) (*model.JobDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Jobs {
		if j := &snap.Jobs[i]; j.Namespace == namespace && j.Name == name {
			out := convert.JobDetail(j, snap, time.Now())
			return &out, nil
		}
	}
	return nil, nil
}

// GetCronJobDetail CronJob 抽屉
func (q *ResourceDetailQuery) GetCronJobDetail(_ context.Context, clusterID, namespace, name string) (*model.CronJobDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.CronJobs {
		if c := &snap.CronJobs[i]; c.Namespace == namespace && c.Name == name {
			out := convert.CronJobDetail(c, snap, time.Now())
			return &out, nil
		}
	}
	return nil, nil
}

// GetPodDetail Pod 抽屉
func (q *ResourceDetailQuery) GetPodDetail(_ context.Context, clusterID, namespace, name string) (*model.PodDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Pods {
		if p := &snap.Pods[i]; p.Summary.Namespace == namespace && p.Summary.Name == name {
			out := convert.PodDetail(p, snap)
			return &out, nil
		}
	}
	return nil, nil
}

// latestOf 某个对象最近一次某种变更的时间；没接变更记录或没有记录为 nil
func (q *ResourceDetailQuery) latestOf(ctx context.Context, clusterID, kind, entityKey string) (*time.Time, error) {
	if q.changes == nil {
		return nil, nil
	}
	latest, err := q.changes.LatestChangeAt(ctx, clusterID, kind)
	if err != nil {
		return nil, fmt.Errorf("读最近的变更: %w", err)
	}
	if t, ok := latest[entityKey]; ok {
		return &t, nil
	}
	return nil, nil
}

// GetK8sServiceDetail Service 抽屉
func (q *ResourceDetailQuery) GetK8sServiceDetail(_ context.Context, clusterID, namespace, name string) (*model.K8sServiceDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Services {
		if s := &snap.Services[i]; s.Summary.Namespace == namespace && s.Summary.Name == name {
			out := convert.K8sServiceDetail(s, snap, time.Now())
			return &out, nil
		}
	}
	return nil, nil
}

// GetIngressDetail Ingress 抽屉；证书取外部探测（取不到时这一栏写没取到，抽屉照出），SLO 入口取路由映射里的域名
func (q *ResourceDetailQuery) GetIngressDetail(ctx context.Context, clusterID, namespace, name string) (*model.IngressDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Ingresses {
		if ing := &snap.Ingresses[i]; ing.Summary.Namespace == namespace && ing.Summary.Name == name {
			out := convert.IngressDetail(ing, serviceresolve.Of(snap).WithBackends(snap.Services))
			out.Certs = q.ingressCerts(ctx, clusterID, tlsHosts(out.TLS))
			if out.SLOHosts, err = q.ingressSLOHosts(ctx, clusterID, &out); err != nil {
				return nil, err
			}
			return &out, nil
		}
	}
	return nil, nil
}

// tlsHosts TLS 里的域名：去重、去掉通配与空串，按出现顺序
func tlsHosts(tls []model.DetailIngressTLS) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, t := range tls {
		for _, h := range t.Hosts {
			if h == "" || strings.Contains(h, "*") || seen[h] {
				continue
			}
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

// ingressCerts 每个域名从外面看到的证书（与探测页同一份判断）
func (q *ResourceDetailQuery) ingressCerts(ctx context.Context, clusterID string, hosts []string) []model.IngressCert {
	out := make([]model.IngressCert, 0, len(hosts))
	if len(hosts) == 0 {
		return out
	}
	byHost := map[string]model.ProbeHostStatus{}
	failed := false
	if q.Probes != nil {
		rows, err := q.Probes.ProbeStatuses(ctx, clusterID)
		if err != nil {
			resourceDetailLog.Warn("读探测结果失败，Ingress 抽屉的证书写没取到", "cluster", clusterID, "err", err)
			failed = true
		}
		for _, r := range rows {
			byHost[r.Host] = r
		}
	}
	for _, h := range hosts {
		c := model.IngressCert{Host: h, State: model.IngressCertNone}
		st, ok := byHost[h]
		switch {
		case failed:
			c.State = model.IngressCertQueryFailed
		case ok && st.CertKnown:
			days := st.CertDaysLeft
			c.State, c.NotAfter, c.DaysLeft = model.IngressCertOK, st.CertNotAfter, &days
			if st.CertExpiring {
				c.State = model.IngressCertExpiring
			}
		}
		out = append(out, c)
	}
	return out
}

// ingressSLOHosts 规则与 TLS 里在 SLO 页有入口的域名（按规则在前、TLS 在后的出现顺序）
func (q *ResourceDetailQuery) ingressSLOHosts(ctx context.Context, clusterID string, d *model.IngressDetail) ([]string, error) {
	out := []string{}
	if q.SLODomains == nil {
		return out, nil
	}
	domains, err := q.SLODomains.GetSLOAllDomains(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读 SLO 的入口: %w", err)
	}
	inSLO := map[string]bool{}
	for _, d := range domains {
		inSLO[d] = true
	}
	seen := map[string]bool{}
	hosts := []string{}
	for _, r := range d.Rules {
		hosts = append(hosts, r.Host)
	}
	for _, h := range append(hosts, tlsHosts(d.TLS)...) {
		if inSLO[h] && !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out, nil
}

// GetNetworkPolicyDetail NetworkPolicy 抽屉
func (q *ResourceDetailQuery) GetNetworkPolicyDetail(_ context.Context, clusterID, namespace, name string) (*model.NetworkPolicyDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.NetworkPolicies {
		if p := &snap.NetworkPolicies[i]; p.Namespace == namespace && p.Name == name {
			out := convert.NetworkPolicyDetail(p)
			return &out, nil
		}
	}
	return nil, nil
}

// GetPVDetail PersistentVolume 抽屉（集群级）
func (q *ResourceDetailQuery) GetPVDetail(_ context.Context, clusterID, _, name string) (*model.PVDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.PersistentVolumes {
		if p := &snap.PersistentVolumes[i]; p.Name == name {
			out := convert.PVDetail(p, snap, time.Now())
			return &out, nil
		}
	}
	return nil, nil
}

// GetPVCDetail PersistentVolumeClaim 抽屉
func (q *ResourceDetailQuery) GetPVCDetail(_ context.Context, clusterID, namespace, name string) (*model.PVCDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.PersistentVolumeClaims {
		if p := &snap.PersistentVolumeClaims[i]; p.Namespace == namespace && p.Name == name {
			out := convert.PVCDetail(p, snap, time.Now())
			return &out, nil
		}
	}
	return nil, nil
}

// GetConfigMapDetail ConfigMap 抽屉（键与谁在用；内容另走 2 级的读内容接口）
func (q *ResourceDetailQuery) GetConfigMapDetail(ctx context.Context, clusterID, namespace, name string) (*model.ConfigMapDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.ConfigMaps {
		if c := &snap.ConfigMaps[i]; c.Namespace == namespace && c.Name == name {
			last, err := q.latestOf(ctx, clusterID, record.KindConfigChanged, namespace+"/configmap/"+name)
			if err != nil {
				return nil, err
			}
			out := convert.ConfigMapDetail(c, snap, last, time.Now())
			return &out, nil
		}
	}
	return nil, nil
}

// GetSecretDetail Secret 抽屉（键与谁在用；内容另走读内容接口）
func (q *ResourceDetailQuery) GetSecretDetail(ctx context.Context, clusterID, namespace, name string) (*model.SecretDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Secrets {
		if s := &snap.Secrets[i]; s.Namespace == namespace && s.Name == name {
			last, err := q.latestOf(ctx, clusterID, record.KindConfigChanged, namespace+"/secret/"+name)
			if err != nil {
				return nil, err
			}
			out := convert.SecretDetail(s, snap, last, time.Now())
			return &out, nil
		}
	}
	return nil, nil
}

// GetServiceAccountDetail ServiceAccount 抽屉
func (q *ResourceDetailQuery) GetServiceAccountDetail(_ context.Context, clusterID, namespace, name string) (*model.ServiceAccountDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.ServiceAccounts {
		if s := &snap.ServiceAccounts[i]; s.Namespace == namespace && s.Name == name {
			out := convert.ServiceAccountDetail(s, snap, time.Now())
			return &out, nil
		}
	}
	return nil, nil
}

// GetResourceQuotaDetail ResourceQuota 抽屉
func (q *ResourceDetailQuery) GetResourceQuotaDetail(_ context.Context, clusterID, namespace, name string) (*model.ResourceQuotaDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.ResourceQuotas {
		if r := &snap.ResourceQuotas[i]; r.Namespace == namespace && r.Name == name {
			out := convert.ResourceQuotaDetail(r)
			return &out, nil
		}
	}
	return nil, nil
}

// GetLimitRangeDetail LimitRange 抽屉
func (q *ResourceDetailQuery) GetLimitRangeDetail(_ context.Context, clusterID, namespace, name string) (*model.LimitRangeDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.LimitRanges {
		if l := &snap.LimitRanges[i]; l.Namespace == namespace && l.Name == name {
			out := convert.LimitRangeDetail(l)
			return &out, nil
		}
	}
	return nil, nil
}

// GetNamespaceDetail Namespace 抽屉（集群级）
func (q *ResourceDetailQuery) GetNamespaceDetail(_ context.Context, clusterID, _, name string) (*model.NamespaceDetail, error) {
	snap, err := q.snapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	for i := range snap.Namespaces {
		if n := &snap.Namespaces[i]; n.Summary.Name == name {
			out := convert.NamespaceDetail(n, snap, time.Now())
			return &out, nil
		}
	}
	return nil, nil
}
