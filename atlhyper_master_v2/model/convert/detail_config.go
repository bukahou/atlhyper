package convert

import (
	"slices"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// 资源抽屉：配置、策略与命名空间几类的详情

// workloadTemplate 一个工作负载与它的 Pod 模板（找「谁在用」）
type workloadTemplate struct {
	ref      model.DetailRef
	template *cluster.PodTemplate
}

// templateKinds workloadTemplates 读的那几类（「谁在用」这一节这一轮采没采到看它们）
var templateKinds = []string{cluster.StaleKindDeployments, cluster.StaleKindStatefulSets, cluster.StaleKindDaemonSets, cluster.StaleKindCronJobs}

func workloadTemplates(snap *cluster.ClusterSnapshot, namespace string) []workloadTemplate {
	var out []workloadTemplate
	add := func(kind, ns, name string, t *cluster.PodTemplate) {
		if ns == namespace {
			out = append(out, workloadTemplate{ref: model.DetailRef{Kind: kind, Namespace: ns, Name: name}, template: t})
		}
	}
	for i := range snap.Deployments {
		d := &snap.Deployments[i]
		add("deployment", d.Summary.Namespace, d.Summary.Name, &d.Template)
	}
	for i := range snap.StatefulSets {
		s := &snap.StatefulSets[i]
		add("statefulset", s.Summary.Namespace, s.Summary.Name, &s.Template)
	}
	for i := range snap.DaemonSets {
		d := &snap.DaemonSets[i]
		add("daemonset", d.Summary.Namespace, d.Summary.Name, &d.Template)
	}
	for i := range snap.CronJobs {
		c := &snap.CronJobs[i]
		add("cronjob", c.Namespace, c.Name, &c.Template)
	}
	return out
}

// templateUses 模板有没有引用这个 ConfigMap / Secret（环境变量的引用或挂载）
func templateUses(t *cluster.PodTemplate, volumeType, envPrefix, name string) bool {
	for _, v := range t.Volumes {
		if v.Type == volumeType && v.Source == name {
			return true
		}
	}
	for _, c := range t.LongRunning() {
		for _, e := range c.Envs {
			if e.ValueFrom == envPrefix+name || strings.HasPrefix(e.ValueFrom, envPrefix+name+"/") {
				return true
			}
		}
	}
	return false
}

// ConfigMapDetail ConfigMap 抽屉；lastChange 为最近一次改动（变更记录，没有为 nil）
func ConfigMapDetail(src *cluster.ConfigMap, snap *cluster.ClusterSnapshot, lastChange *time.Time, now time.Time) model.ConfigMapDetail {
	used := []model.DetailRef{}
	for _, w := range workloadTemplates(snap, src.Namespace) {
		if templateUses(w.template, "ConfigMap", "configmap:", src.Name) {
			used = append(used, w.ref)
		}
	}
	return model.ConfigMapDetail{
		Name: src.Name, Namespace: src.Namespace, Keys: sortedStrings(src.DataKeys), KeySizes: configMapKeySizes(src),
		LastChange: stampPtr(lastChange), UsedBy: used, UsedByCollection: RelatedCollectionOf(snap, now, templateKinds...),
		CreatedAt: stamp(src.CreatedAt),
	}
}

// configMapKeySizes 每个键的大小（按键名排）；Agent 没报大小的键不列（旧版 Agent 时为空数组）
func configMapKeySizes(src *cluster.ConfigMap) []model.ConfigMapKeySize {
	out := []model.ConfigMapKeySize{}
	for _, k := range sortedStrings(src.DataKeys) {
		if n, ok := src.KeySizes[k]; ok {
			out = append(out, model.ConfigMapKeySize{Key: k, Bytes: n, Binary: slices.Contains(src.BinaryKeys, k)})
		}
	}
	return out
}

// SecretDetail Secret 抽屉：谁在用 = 引用它的工作负载 + 拉镜像用它的 ServiceAccount + 用它做证书的 Ingress
func SecretDetail(src *cluster.Secret, snap *cluster.ClusterSnapshot, lastChange *time.Time, now time.Time) model.SecretDetail {
	used := []model.DetailRef{}
	for _, w := range workloadTemplates(snap, src.Namespace) {
		pulls := false
		for _, n := range w.template.ImagePullSecrets {
			pulls = pulls || n == src.Name
		}
		if pulls || templateUses(w.template, "Secret", "secret:", src.Name) {
			used = append(used, w.ref)
		}
	}
	for i := range snap.ServiceAccounts {
		sa := &snap.ServiceAccounts[i]
		if sa.Namespace != src.Namespace {
			continue
		}
		for _, n := range sa.ImagePullSecretNames {
			if n == src.Name {
				used = append(used, model.DetailRef{Kind: "serviceaccount", Namespace: sa.Namespace, Name: sa.Name})
				break
			}
		}
	}
	for i := range snap.Ingresses {
		ing := &snap.Ingresses[i]
		if ing.Summary.Namespace != src.Namespace {
			continue
		}
		for _, t := range ing.Spec.TLS {
			if t.SecretName == src.Name {
				used = append(used, model.DetailRef{Kind: "ingress", Namespace: ing.Summary.Namespace, Name: ing.Summary.Name})
				break
			}
		}
	}
	return model.SecretDetail{
		Name: src.Name, Namespace: src.Namespace, Type: src.Type, Keys: sortedStrings(src.DataKeys),
		LastChange: stampPtr(lastChange), UsedBy: used,
		UsedByCollection: RelatedCollectionOf(snap, now, append(slices.Clone(templateKinds), cluster.StaleKindServiceAccounts, cluster.StaleKindIngresses)...),
		CreatedAt:        stamp(src.CreatedAt),
	}
}

// ServiceAccountDetail ServiceAccount 抽屉：谁在用 = 模板里写了它的工作负载（没写的用 default）
func ServiceAccountDetail(src *cluster.ServiceAccount, snap *cluster.ClusterSnapshot, now time.Time) model.ServiceAccountDetail {
	used := []model.DetailRef{}
	for _, w := range workloadTemplates(snap, src.Namespace) {
		name := w.template.ServiceAccountName
		if name == "" {
			name = "default"
		}
		if name == src.Name {
			used = append(used, w.ref)
		}
	}
	return model.ServiceAccountDetail{
		Name: src.Name, Namespace: src.Namespace, Automount: src.AutomountServiceAccountToken,
		Secrets: nonNil(src.SecretNames), ImagePullSecrets: nonNil(src.ImagePullSecretNames),
		UsedBy: used, UsedByCollection: RelatedCollectionOf(snap, now, templateKinds...), CreatedAt: src.CreatedAt,
	}
}

// ResourceQuotaDetail ResourceQuota 抽屉
func ResourceQuotaDetail(src *cluster.ResourceQuota) model.ResourceQuotaDetail {
	usage, status := quotaUsage(src.Hard, src.Used)
	return model.ResourceQuotaDetail{Name: src.Name, Namespace: src.Namespace, Status: status, Scopes: nonNil(src.Scopes), Usage: usage, CreatedAt: src.CreatedAt}
}

// LimitRangeDetail LimitRange 抽屉：每组按资源列出默认申请、默认上限、最少、最多
func LimitRangeDetail(src *cluster.LimitRange) model.LimitRangeDetail {
	groups := make([]model.LimitRangeGroup, 0, len(src.Items))
	for _, it := range src.Items {
		names := map[string]bool{}
		for _, m := range []map[string]string{it.Default, it.DefaultRequest, it.Min, it.Max} {
			for k := range m {
				names[k] = true
			}
		}
		keys := make([]string, 0, len(names))
		for k := range names {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		limits := make([]model.LimitRangeLimit, 0, len(keys))
		for _, k := range keys {
			limits = append(limits, model.LimitRangeLimit{Resource: k, DefaultRequest: it.DefaultRequest[k], Default: it.Default[k], Min: it.Min[k], Max: it.Max[k]})
		}
		groups = append(groups, model.LimitRangeGroup{Type: it.Type, Limits: limits})
	}
	return model.LimitRangeDetail{Name: src.Name, Namespace: src.Namespace, Groups: groups, CreatedAt: src.CreatedAt}
}

// namespaceKinds 命名空间抽屉里「里面有什么」的顺序
var namespaceKinds = []string{"pod", "deployment", "statefulset", "daemonset", "job", "cronjob", "service", "ingress", "persistentvolumeclaim", "configmap", "secret", "serviceaccount", "networkpolicy", "resourcequota", "limitrange"}

// NamespaceDetail Namespace 抽屉：各类有几个、不正常的几个（与资源个数同一套规则）、配额用得最多的一项、网络策略各管什么。
// 各类带到 now 为止这一轮的采集情况；不是这一轮采到的类即使是 0 也列出（不能当成这个命名空间里没有），采到且为 0 的不列
func NamespaceDetail(src *cluster.Namespace, snap *cluster.ClusterSnapshot, now time.Time) model.NamespaceDetail {
	sub := namespaceSnapshot(snap, src.Summary.Name)
	abnormal := AbnormalCounts(sub)
	n := map[string]int{
		"pod": len(sub.Pods), "deployment": len(sub.Deployments), "statefulset": len(sub.StatefulSets), "daemonset": len(sub.DaemonSets),
		"job": len(sub.Jobs), "cronjob": len(sub.CronJobs), "service": len(sub.Services), "ingress": len(sub.Ingresses),
		"persistentvolumeclaim": len(sub.PersistentVolumeClaims), "configmap": len(sub.ConfigMaps), "secret": len(sub.Secrets),
		"serviceaccount": len(sub.ServiceAccounts), "networkpolicy": len(sub.NetworkPolicies), "resourcequota": len(sub.ResourceQuotas), "limitrange": len(sub.LimitRanges),
	}
	counts := []model.NamespaceCount{}
	for _, k := range namespaceKinds {
		collection := KindCollectionOf(snap, k, now)
		if n[k] > 0 || collection.State != cluster.CollectionCollected {
			counts = append(counts, model.NamespaceCount{Kind: k, Count: n[k], Abnormal: abnormal[k], Collection: collection})
		}
	}
	quotas := []model.NamespaceQuota{}
	for i := range sub.ResourceQuotas {
		q := &sub.ResourceQuotas[i]
		usage, status := quotaUsage(q.Hard, q.Used)
		nq := model.NamespaceQuota{Name: q.Name, Status: status}
		if len(usage) > 0 && usage[0].Ratio != nil {
			nq.Top = &usage[0]
		}
		quotas = append(quotas, nq)
	}
	policies := []model.NamespacePolicy{}
	for i := range sub.NetworkPolicies {
		d := NetworkPolicyDetail(&sub.NetworkPolicies[i])
		policies = append(policies, model.NamespacePolicy{Name: d.Name, Ingress: d.Ingress, Egress: d.Egress})
	}
	labels := src.Labels
	if labels == nil {
		labels = map[string]string{}
	}
	return model.NamespaceDetail{
		Name: src.Summary.Name, Phase: src.Status.Phase, Counts: counts, Quotas: quotas, Policies: policies,
		Labels: labels, CreatedAt: src.Summary.CreatedAt,
	}
}

// namespaceSnapshot 只含这个命名空间里对象的快照（命名空间抽屉的计数与规则用）
func namespaceSnapshot(snap *cluster.ClusterSnapshot, ns string) *cluster.ClusterSnapshot {
	out := &cluster.ClusterSnapshot{}
	for _, x := range snap.Pods {
		if x.Summary.Namespace == ns {
			out.Pods = append(out.Pods, x)
		}
	}
	for _, x := range snap.Deployments {
		if x.Summary.Namespace == ns {
			out.Deployments = append(out.Deployments, x)
		}
	}
	for _, x := range snap.StatefulSets {
		if x.Summary.Namespace == ns {
			out.StatefulSets = append(out.StatefulSets, x)
		}
	}
	for _, x := range snap.DaemonSets {
		if x.Summary.Namespace == ns {
			out.DaemonSets = append(out.DaemonSets, x)
		}
	}
	for _, x := range snap.Jobs {
		if x.Namespace == ns {
			out.Jobs = append(out.Jobs, x)
		}
	}
	for _, x := range snap.CronJobs {
		if x.Namespace == ns {
			out.CronJobs = append(out.CronJobs, x)
		}
	}
	for _, x := range snap.Services {
		if x.Summary.Namespace == ns {
			out.Services = append(out.Services, x)
		}
	}
	for _, x := range snap.Ingresses {
		if x.Summary.Namespace == ns {
			out.Ingresses = append(out.Ingresses, x)
		}
	}
	for _, x := range snap.PersistentVolumeClaims {
		if x.Namespace == ns {
			out.PersistentVolumeClaims = append(out.PersistentVolumeClaims, x)
		}
	}
	for _, x := range snap.ConfigMaps {
		if x.Namespace == ns {
			out.ConfigMaps = append(out.ConfigMaps, x)
		}
	}
	for _, x := range snap.Secrets {
		if x.Namespace == ns {
			out.Secrets = append(out.Secrets, x)
		}
	}
	for _, x := range snap.ServiceAccounts {
		if x.Namespace == ns {
			out.ServiceAccounts = append(out.ServiceAccounts, x)
		}
	}
	for _, x := range snap.NetworkPolicies {
		if x.Namespace == ns {
			out.NetworkPolicies = append(out.NetworkPolicies, x)
		}
	}
	for _, x := range snap.ResourceQuotas {
		if x.Namespace == ns {
			out.ResourceQuotas = append(out.ResourceQuotas, x)
		}
	}
	for _, x := range snap.LimitRanges {
		if x.Namespace == ns {
			out.LimitRanges = append(out.LimitRanges, x)
		}
	}
	for _, x := range snap.Events {
		if x.Namespace == ns {
			out.Events = append(out.Events, x)
		}
	}
	return out
}

func sortedStrings(s []string) []string {
	out := append([]string{}, s...)
	sort.Strings(out)
	return out
}
