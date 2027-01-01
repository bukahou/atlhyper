package capacity

import (
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// workloadSpec 一个工作负载：期望的 Pod 模板（申请与上限取这里）与现在的 Pod 数
type workloadSpec struct {
	ref        model.CapacityWorkload
	containers []cluster.ContainerDetail
	sidecars   []cluster.ContainerDetail // 只列用量，不判断、不给建议：还不能在这里改它
	pods       int
	podNames   []string // 快照里现在的 Pod（调低申请要它们各自都有持续的读数）
}

// workloadIndex 从快照把 Pod 名认回工作负载。
// 窗口内的 Pod 可能已经不在了（滚动更新换了 ReplicaSet）：Deployment 的 Pod 名以 ReplicaSet 名开头，
// StatefulSet 的 Pod 名是「名字-序号」，按这两条认；认不出来的（已删的工作负载、裸 Pod、Job）不算
type workloadIndex struct {
	specs   map[string]*workloadSpec // ns/Kind/name → 工作负载
	byPod   map[string]string        // ns/pod → 工作负载键（快照里现在的 Pod）
	rsOwner map[string]string        // ns/replicaset → 工作负载键
	sts     map[string]string        // ns/statefulset → 工作负载键
}

func workloadKey(kind, ns, name string) string { return ns + "/" + kind + "/" + name }

func indexWorkloads(snap *cluster.ClusterSnapshot) *workloadIndex {
	idx := &workloadIndex{specs: map[string]*workloadSpec{}, byPod: map[string]string{}, rsOwner: map[string]string{}, sts: map[string]string{}}
	if snap == nil {
		return idx
	}
	add := func(kind, ns, name string, tpl cluster.PodTemplate) string {
		k := workloadKey(kind, ns, name)
		idx.specs[k] = &workloadSpec{ref: model.CapacityWorkload{Kind: kind, Namespace: ns, Name: name}, containers: tpl.Containers, sidecars: tpl.Sidecars}
		return k
	}
	for i := range snap.Deployments {
		d := &snap.Deployments[i]
		add("Deployment", d.Summary.Namespace, d.Summary.Name, d.Template)
	}
	for i := range snap.StatefulSets {
		s := &snap.StatefulSets[i]
		idx.sts[s.Summary.Namespace+"/"+s.Summary.Name] = add("StatefulSet", s.Summary.Namespace, s.Summary.Name, s.Template)
	}
	for i := range snap.DaemonSets {
		d := &snap.DaemonSets[i]
		add("DaemonSet", d.Summary.Namespace, d.Summary.Name, d.Template)
	}
	for i := range snap.ReplicaSets {
		rs := &snap.ReplicaSets[i]
		if rs.OwnerKind == "Deployment" {
			idx.rsOwner[rs.Namespace+"/"+rs.Name] = workloadKey("Deployment", rs.Namespace, rs.OwnerName)
		}
	}
	for i := range snap.Pods {
		p := &snap.Pods[i].Summary
		var k string
		switch p.OwnerKind {
		case "ReplicaSet":
			k = idx.rsOwner[p.Namespace+"/"+p.OwnerName]
		case "StatefulSet", "DaemonSet":
			k = workloadKey(p.OwnerKind, p.Namespace, p.OwnerName)
		}
		if spec := idx.specs[k]; spec != nil {
			idx.byPod[p.Namespace+"/"+p.Name] = k
			spec.pods++
			spec.podNames = append(spec.podNames, p.Name)
		}
	}
	return idx
}

// workloadOf 一个 Pod 属于哪个工作负载；认不出来为空串
func (idx *workloadIndex) workloadOf(ns, pod string) string {
	if k, ok := idx.byPod[ns+"/"+pod]; ok {
		return k
	}
	// 已经不在的 Pod：Deployment 的 Pod 名 = ReplicaSet 名 + "-" + 5 位后缀
	if cut := strings.LastIndex(pod, "-"); cut > 0 {
		if k, ok := idx.rsOwner[ns+"/"+pod[:cut]]; ok {
			return k
		}
		if isOrdinal(pod[cut+1:]) {
			if k, ok := idx.sts[ns+"/"+pod[:cut]]; ok {
				return k
			}
		}
	}
	return ""
}

func isOrdinal(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
