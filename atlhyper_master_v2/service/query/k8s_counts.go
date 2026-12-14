package query

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
)

// layoutKind 一类资源：小写的 K8s 类型、属于哪个页签、在快照里的采集器类别名
type layoutKind struct{ kind, group, staleKind string }

// resourceLayout 21 类资源属于哪个页签、在左侧哪个分类下（顺序即显示顺序）
var resourceLayout = []struct {
	section string
	kinds   []layoutKind
}{
	{"workloads", []layoutKind{{"deployment", "workloads", cluster.StaleKindDeployments}, {"statefulset", "workloads", cluster.StaleKindStatefulSets}, {"daemonset", "workloads", cluster.StaleKindDaemonSets}, {"job", "workloads", cluster.StaleKindJobs}, {"cronjob", "workloads", cluster.StaleKindCronJobs}, {"hpa", "workloads", cluster.StaleKindHPAs}}},
	{"instances", []layoutKind{{"pod", "pods", cluster.StaleKindPods}}},
	{"network", []layoutKind{{"service", "network", cluster.StaleKindServices}, {"gateway", "network", cluster.StaleKindGateways}, {"httproute", "network", cluster.StaleKindHTTPRoutes}, {"ingress", "network", cluster.StaleKindIngresses}, {"networkpolicy", "network", cluster.StaleKindNetworkPolicies}}},
	{"storage", []layoutKind{{"persistentvolume", "storage", cluster.StaleKindPersistentVolumes}, {"persistentvolumeclaim", "storage", cluster.StaleKindPersistentVolumeClaims}}},
	{"config", []layoutKind{{"configmap", "config", cluster.StaleKindConfigMaps}, {"secret", "config", cluster.StaleKindSecrets}, {"serviceaccount", "config", cluster.StaleKindServiceAccounts}}},
	{"policy", []layoutKind{{"resourcequota", "config", cluster.StaleKindResourceQuotas}, {"limitrange", "config", cluster.StaleKindLimitRanges}, {"namespace", "config", cluster.StaleKindNamespaces}}},
	{"records", []layoutKind{{"event", "events", cluster.StaleKindEvents}}},
}

// resourceGroups 页签顺序
var resourceGroups = []string{"workloads", "pods", "network", "storage", "config", "events"}

// GetResourceCounts 各类资源的个数；还没有快照时返回 (nil, nil)
func (q *K8sQuery) GetResourceCounts(ctx context.Context, clusterID string) (*model.ResourceCounts, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	return resourceCounts(snap, time.Now()), nil
}

func resourceCounts(snap *cluster.ClusterSnapshot, now time.Time) *model.ResourceCounts {
	n := map[string]int{
		"deployment": len(snap.Deployments), "statefulset": len(snap.StatefulSets), "daemonset": len(snap.DaemonSets),
		"job": len(snap.Jobs), "cronjob": len(snap.CronJobs), "pod": len(snap.Pods),
		"service": len(snap.Services), "ingress": len(snap.Ingresses), "networkpolicy": len(snap.NetworkPolicies),
		"persistentvolume": len(snap.PersistentVolumes), "persistentvolumeclaim": len(snap.PersistentVolumeClaims),
		"configmap": len(snap.ConfigMaps), "secret": len(snap.Secrets), "serviceaccount": len(snap.ServiceAccounts),
		"resourcequota": len(snap.ResourceQuotas), "limitrange": len(snap.LimitRanges), "namespace": len(snap.Namespaces),
		"event": len(snap.Events), "hpa": len(snap.HPAs), "httproute": len(snap.HTTPRoutes), "gateway": len(snap.Gateways),
	}
	abnormal := abnormalCounts(snap)
	out := &model.ResourceCounts{Groups: []model.ResourceGroupCount{}, Sections: []model.ResourceSection{}}
	groupCount := map[string]int{}
	groupFirst := map[string]string{}
	groupGaps := map[string][]model.ResourceGroupGap{}
	for _, sec := range resourceLayout {
		s := model.ResourceSection{Key: sec.section, Kinds: []model.ResourceKindCount{}}
		for _, k := range sec.kinds {
			collection := convert.ListCollectionOf(snap, k.staleKind, now)
			s.Kinds = append(s.Kinds, model.ResourceKindCount{Kind: k.kind, Group: k.group, Count: n[k.kind], Abnormal: abnormal[k.kind], Collection: collection})
			groupCount[k.group] += n[k.kind]
			if groupFirst[k.group] == "" {
				groupFirst[k.group] = k.kind
			}
			if collection.State != cluster.CollectionCollected {
				groupGaps[k.group] = append(groupGaps[k.group], model.ResourceGroupGap{Kind: k.kind, Collection: collection})
			}
		}
		out.Sections = append(out.Sections, s)
	}
	for _, g := range resourceGroups {
		gaps := groupGaps[g]
		if gaps == nil {
			gaps = []model.ResourceGroupGap{}
		}
		out.Groups = append(out.Groups, model.ResourceGroupCount{Key: g, Count: groupCount[g], First: groupFirst[g], Incomplete: gaps})
	}
	return out
}
