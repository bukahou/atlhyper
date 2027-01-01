package investigation

// workload_constraints.go 调查上下文「改动前要对照的现有配置」：事件主体（Pod 取它所属的 Deployment / StatefulSet）现在的
// 期望副本数、更新策略、挂的 PVC 与访问模式。只读快照，按快照原样写；快照里没有的写明读不到。
// 应用自己允不允许几个实例同时写入，快照里没有，这里不推

import (
	"fmt"
	"strings"

	"AtlHyper/model/cluster"
)

// accessModeNotes 卷的访问模式：同一时刻能挂到几个节点 / Pod 上（K8s 的定义）
var accessModeNotes = map[string]string{
	"ReadWriteOncePod": "同一时刻只能被一个 Pod 挂载",
	"ReadWriteOnce":    "同一时刻只能挂在一个节点上（同一节点上的几个 Pod 可以同时挂）",
	"ReadOnlyMany":     "可以同时只读挂在多个节点上",
	"ReadWriteMany":    "可以同时读写挂在多个节点上",
}

// buildWorkloadConstraints 主体不是 Deployment / StatefulSet / 属于它们的 Pod 时为空串；快照拿不到时写明读不到
func buildWorkloadConstraints(snap *cluster.ClusterSnapshot, subject string) string {
	parts := strings.SplitN(subject, "/", 3)
	if len(parts) != 3 {
		return ""
	}
	ns, kind, name := parts[0], parts[1], parts[2]
	if kind != "deployment" && kind != "statefulset" && kind != "pod" {
		return ""
	}
	if snap == nil {
		return "集群快照拿不到：副本数、更新策略与挂的卷读不到。\n"
	}
	if kind == "pod" {
		chain, found := snap.PodOwnerChain(ns, name)
		if !found {
			return fmt.Sprintf("Pod %s/%s 不在现在的快照里：它所属对象的副本数、更新策略与挂的卷读不到。\n", ns, name)
		}
		kind, name = "", ""
		for _, o := range chain {
			if o.Kind == "Deployment" || o.Kind == "StatefulSet" {
				kind, name = strings.ToLower(o.Kind), o.Name
			}
		}
		if kind == "" {
			return ""
		}
	}
	if kind == "deployment" {
		for i := range snap.Deployments {
			if d := &snap.Deployments[i]; d.Summary.Namespace == ns && d.Summary.Name == name {
				return describeDeployment(snap, d)
			}
		}
	} else {
		for i := range snap.StatefulSets {
			if s := &snap.StatefulSets[i]; s.Summary.Namespace == ns && s.Summary.Name == name {
				return describeStatefulSet(snap, s)
			}
		}
	}
	return fmt.Sprintf("%s %s/%s 不在现在的快照里：副本数、更新策略与挂的卷读不到。\n", kindTitle(kind), ns, name)
}

func kindTitle(kind string) string {
	if kind == "statefulset" {
		return "StatefulSet"
	}
	return "Deployment"
}

func describeDeployment(snap *cluster.ClusterSnapshot, d *cluster.Deployment) string {
	var b strings.Builder
	replicas := d.Summary.Replicas
	if d.Spec.Replicas != nil {
		replicas = *d.Spec.Replicas
	}
	fmt.Fprintf(&b, "- Deployment %s/%s：期望 %d 个副本（现在就绪 %d）", d.Summary.Namespace, d.Summary.Name, replicas, d.Summary.Ready)
	strategy := d.Summary.Strategy
	if d.Spec.Strategy != nil && d.Spec.Strategy.Type != "" {
		strategy = d.Spec.Strategy.Type
	}
	switch strategy {
	case "Recreate":
		b.WriteString("；更新策略 Recreate：先停掉全部旧 Pod 再起新的，换版时有一段没有实例在跑")
	case "RollingUpdate":
		b.WriteString("；更新策略 RollingUpdate")
		if ru := d.Spec.Strategy; ru != nil && ru.RollingUpdate != nil {
			fmt.Fprintf(&b, "（maxSurge %s，maxUnavailable %s）", orUnset(ru.RollingUpdate.MaxSurge), orUnset(ru.RollingUpdate.MaxUnavailable))
		}
	case "":
		b.WriteString("；更新策略读不到")
	default:
		b.WriteString("；更新策略 " + strategy)
	}
	b.WriteString("\n")
	writeClaimVolumes(&b, snap, d.Summary.Namespace, d.Template.Volumes)
	return b.String()
}

func describeStatefulSet(snap *cluster.ClusterSnapshot, s *cluster.StatefulSet) string {
	var b strings.Builder
	replicas := s.Summary.Replicas
	if s.Spec.Replicas != nil {
		replicas = *s.Spec.Replicas
	}
	fmt.Fprintf(&b, "- StatefulSet %s/%s：期望 %d 个副本（现在就绪 %d）", s.Summary.Namespace, s.Summary.Name, replicas, s.Summary.Ready)
	switch u := s.Spec.UpdateStrategy; {
	case u == nil || u.Type == "":
		b.WriteString("；更新策略读不到")
	case u.Type == "OnDelete":
		b.WriteString("；更新策略 OnDelete：模板改了之后要删掉旧 Pod 才会换成新的")
	default:
		b.WriteString("；更新策略 " + u.Type + "（按序号从大到小一个一个换")
		if u.Partition != nil && *u.Partition > 0 {
			fmt.Fprintf(&b, "，序号小于 %d 的不换", *u.Partition)
		}
		b.WriteString("）")
	}
	if s.Spec.PodManagementPolicy != "" {
		b.WriteString("；Pod 管理策略 " + s.Spec.PodManagementPolicy)
	}
	b.WriteString("\n")
	for _, t := range s.Spec.VolumeClaimTemplates {
		fmt.Fprintf(&b, "  - 每个副本各一个卷 %s：%s\n", t.Name, accessModesText(t.AccessModes))
	}
	writeClaimVolumes(&b, snap, s.Summary.Namespace, s.Template.Volumes)
	return b.String()
}

// writeClaimVolumes 模板里挂的 PVC（几个副本共用同一个）：访问模式按快照里的 PVC 写，找不到的写明读不到
func writeClaimVolumes(b *strings.Builder, snap *cluster.ClusterSnapshot, ns string, volumes []cluster.VolumeSpec) {
	for _, v := range volumes {
		if v.Type != "PVC" || v.Source == "" {
			continue
		}
		var pvc *cluster.PersistentVolumeClaim
		for i := range snap.PersistentVolumeClaims {
			if c := &snap.PersistentVolumeClaims[i]; c.Namespace == ns && c.Name == v.Source {
				pvc = c
				break
			}
		}
		if pvc == nil {
			fmt.Fprintf(b, "  - 所有副本共用的卷 %s：快照里没有这个 PVC，访问模式读不到\n", v.Source)
			continue
		}
		fmt.Fprintf(b, "  - 所有副本共用的卷 %s：%s\n", v.Source, accessModesText(pvc.AccessModes))
	}
}

func accessModesText(modes []string) string {
	if len(modes) == 0 {
		return "访问模式读不到"
	}
	parts := make([]string, len(modes))
	for i, m := range modes {
		if note, ok := accessModeNotes[m]; ok {
			parts[i] = m + "（" + note + "）"
		} else {
			parts[i] = m
		}
	}
	return "访问模式 " + strings.Join(parts, "、")
}

func orUnset(v string) string {
	if v == "" {
		return "默认"
	}
	return v
}
