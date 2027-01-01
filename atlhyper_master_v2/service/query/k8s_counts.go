package query

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
)

// layoutKind 一类资源：小写的 K8s 类型、属于哪个页签（采集器类别名见 convert.StaleKindOf）
type layoutKind struct{ kind, group string }

// resourceLayout 21 类资源属于哪个页签、在左侧哪个分类下（顺序即显示顺序）
var resourceLayout = []struct {
	section string
	kinds   []layoutKind
}{
	{"workloads", []layoutKind{{"deployment", "workloads"}, {"statefulset", "workloads"}, {"daemonset", "workloads"}, {"job", "workloads"}, {"cronjob", "workloads"}, {"hpa", "workloads"}}},
	{"instances", []layoutKind{{"pod", "pods"}}},
	{"network", []layoutKind{{"service", "network"}, {"gateway", "network"}, {"httproute", "network"}, {"ingress", "network"}, {"networkpolicy", "network"}}},
	{"storage", []layoutKind{{"persistentvolume", "storage"}, {"persistentvolumeclaim", "storage"}}},
	{"config", []layoutKind{{"configmap", "config"}, {"secret", "config"}, {"serviceaccount", "config"}}},
	{"policy", []layoutKind{{"resourcequota", "config"}, {"limitrange", "config"}, {"namespace", "config"}}},
	{"records", []layoutKind{{"event", "events"}}},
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
			collection := convert.KindCollectionOf(snap, k.kind, now)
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
