package query

import (
	"context"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// resourceLayout 21 类资源属于哪个页签、在左侧哪个分类下（顺序即显示顺序）
var resourceLayout = []struct {
	section string
	kinds   []struct{ kind, group string }
}{
	{"workloads", []struct{ kind, group string }{{"deployment", "workloads"}, {"statefulset", "workloads"}, {"daemonset", "workloads"}, {"job", "workloads"}, {"cronjob", "workloads"}, {"hpa", "workloads"}}},
	{"instances", []struct{ kind, group string }{{"pod", "pods"}}},
	{"network", []struct{ kind, group string }{{"service", "network"}, {"gateway", "network"}, {"httproute", "network"}, {"ingress", "network"}, {"networkpolicy", "network"}}},
	{"storage", []struct{ kind, group string }{{"persistentvolume", "storage"}, {"persistentvolumeclaim", "storage"}}},
	{"config", []struct{ kind, group string }{{"configmap", "config"}, {"secret", "config"}, {"serviceaccount", "config"}}},
	{"policy", []struct{ kind, group string }{{"resourcequota", "config"}, {"limitrange", "config"}, {"namespace", "config"}}},
	{"records", []struct{ kind, group string }{{"event", "events"}}},
}

// resourceGroups 页签顺序
var resourceGroups = []string{"workloads", "pods", "network", "storage", "config", "events"}

// GetResourceCounts 各类资源的个数；还没有快照时返回 (nil, nil)
func (q *K8sQuery) GetResourceCounts(ctx context.Context, clusterID string) (*model.ResourceCounts, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	return resourceCounts(snap), nil
}

func resourceCounts(snap *cluster.ClusterSnapshot) *model.ResourceCounts {
	n := map[string]int{
		"deployment": len(snap.Deployments), "statefulset": len(snap.StatefulSets), "daemonset": len(snap.DaemonSets),
		"job": len(snap.Jobs), "cronjob": len(snap.CronJobs), "pod": len(snap.Pods),
		"service": len(snap.Services), "ingress": len(snap.Ingresses), "networkpolicy": len(snap.NetworkPolicies),
		"persistentvolume": len(snap.PersistentVolumes), "persistentvolumeclaim": len(snap.PersistentVolumeClaims),
		"configmap": len(snap.ConfigMaps), "secret": len(snap.Secrets), "serviceaccount": len(snap.ServiceAccounts),
		"resourcequota": len(snap.ResourceQuotas), "limitrange": len(snap.LimitRanges), "namespace": len(snap.Namespaces),
		"event": len(snap.Events), "hpa": len(snap.HPAs), "httproute": len(snap.HTTPRoutes), "gateway": len(snap.Gateways),
	}
	// Agent 没有读权限、没采到的类（与「集群里没有」分开）
	notCollected := map[string]bool{"gateway": snap.GatewaysNotCollected}
	abnormal := abnormalCounts(snap)
	out := &model.ResourceCounts{Groups: []model.ResourceGroupCount{}, Sections: []model.ResourceSection{}}
	groupCount := map[string]int{}
	groupFirst := map[string]string{}
	for _, sec := range resourceLayout {
		s := model.ResourceSection{Key: sec.section, Kinds: []model.ResourceKindCount{}}
		for _, k := range sec.kinds {
			s.Kinds = append(s.Kinds, model.ResourceKindCount{Kind: k.kind, Group: k.group, Count: n[k.kind], Abnormal: abnormal[k.kind], NotCollected: notCollected[k.kind]})
			groupCount[k.group] += n[k.kind]
			if groupFirst[k.group] == "" {
				groupFirst[k.group] = k.kind
			}
		}
		out.Sections = append(out.Sections, s)
	}
	for _, g := range resourceGroups {
		out.Groups = append(out.Groups, model.ResourceGroupCount{Key: g, Count: groupCount[g], First: groupFirst[g]})
	}
	return out
}
