package alertcond

import (
	"fmt"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

// pvcReadings 存储卷用量占容量的比例（容量不知道的不算）。挂在 Pod 上的读数落在那个 Pod（按名字排第一个；事件主体随之是它的工作负载，
// 故障链从它画起）；没有 Pod 挂着的落在 PVC 自身
func pvcReadings(snap *cluster.ClusterSnapshot, t model.ConditionTarget, metric string) []reading {
	if metric != "pvc.usage_pct" || snap.OTel == nil {
		return nil
	}
	var mountedBy map[string]string // PVC → 挂着它的 Pod（同一命名空间）
	var out []reading
	wholeDisk, seen := snap.WholeDiskVolumes(), map[string]bool{}
	_, reused := snap.OTel.ReusedFrom(cluster.OTelSignalVolumes)
	for _, v := range snap.OTel.VolumesNow {
		if v.Namespace != t.Namespace || (t.Name != "" && v.PVC != t.Name) || v.CapacityBytes <= 0 {
			continue
		}
		if node, ok := wholeDisk[v.Namespace+"/"+v.PVC]; ok && t.Name == "" {
			disk := fmt.Sprint(node, "/", v.CapacityBytes)
			if seen[disk] {
				continue // 报的是整块盘的用量，同一块盘上的前一个已经说了
			}
			seen[disk] = true
		}
		if mountedBy == nil {
			mountedBy = podsMountingPVCs(snap, t.Namespace)
		}
		r := reading{entityKey: aiops.EntityKey(v.Namespace, "pvc", v.PVC), kind: "pvc", namespace: v.Namespace, name: v.PVC,
			value: float64(v.UsedBytes) / float64(v.CapacityBytes) * 100, notNew: reused}
		if pod := mountedBy[v.PVC]; pod != "" {
			r.entityKey, r.kind, r.name = aiops.EntityKey(v.Namespace, "pod", pod), "pod", pod
		}
		out = append(out, r)
	}
	return out
}

// podsMountingPVCs 命名空间里各 PVC 由哪个 Pod 挂着（几个 Pod 挂同一个时取名字排第一的，结果稳定）
func podsMountingPVCs(snap *cluster.ClusterSnapshot, namespace string) map[string]string {
	out := map[string]string{}
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.Namespace != namespace {
			continue
		}
		for _, vol := range p.Volumes {
			if vol.Type != "PVC" || vol.Source == "" {
				continue
			}
			if cur, ok := out[vol.Source]; !ok || p.Summary.Name < cur {
				out[vol.Source] = p.Summary.Name
			}
		}
	}
	return out
}
