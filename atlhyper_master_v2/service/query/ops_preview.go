// atlhyper_master_v2/service/query/ops_preview.go
// 写操作弹窗里的事实与提醒：从最新快照里数
package query

import (
	"context"
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// GetOpsPreview 某个对象做某个动作之前要知道的事。还没有快照时返回 (nil, nil)
func (q *K8sQuery) GetOpsPreview(ctx context.Context, clusterID string, req model.OpsPreviewRequest) (*model.OpsPreview, error) {
	if !model.OpsPreviewAllowed(req.Kind, req.Action) {
		return nil, fmt.Errorf("%w：%s %s", model.ErrPreviewNotAllowed, req.Kind, req.Action)
	}
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil || snap == nil {
		return nil, err
	}
	return opsPreview(snap, req)
}

func opsPreview(snap *cluster.ClusterSnapshot, req model.OpsPreviewRequest) (*model.OpsPreview, error) {
	kind, action, namespace, name := req.Kind, req.Action, req.Namespace, req.Name
	out := &model.OpsPreview{Kind: kind, Action: action, Facts: []model.Phrase{}, Warnings: []model.Phrase{}, Containers: []model.PreviewContainer{}}
	switch kind {
	case "deployment":
		d := findDeployment(snap, namespace, name)
		if d == nil {
			return nil, model.ErrPreviewTargetNotFound
		}
		workloadPreview(snap, "Deployment", req, d.Summary.Replicas, d.Template.Containers, out)
		counts := map[string]any{"value": d.Summary.Replicas, "ready": d.Summary.Ready}
		out.Facts = append(out.Facts, model.NewPhrase(model.PreviewReplicasNow, counts))
		if action != "scale" && d.Summary.Ready < d.Summary.Replicas {
			out.Warnings = append(out.Warnings, model.NewPhrase(model.PreviewNotReady, counts))
		}
		if action == "image" {
			for i, c := range d.Template.LongRunning() {
				out.Containers = append(out.Containers, model.PreviewContainer{Name: c.Name, Image: c.Image, Sidecar: i >= len(d.Template.Containers)})
			}
		}
	case "statefulset":
		s := findStatefulSet(snap, namespace, name)
		if s == nil {
			return nil, model.ErrPreviewTargetNotFound
		}
		replicasPreview(s.Summary.Replicas, s.Summary.Ready, out)
		workloadPreview(snap, "StatefulSet", req, s.Summary.Replicas, s.Template.Containers, out)
	case "daemonset":
		d := findDaemonSet(snap, namespace, name)
		if d == nil {
			return nil, model.ErrPreviewTargetNotFound
		}
		replicasPreview(d.Summary.DesiredNumberScheduled, d.Summary.NumberReady, out)
		workloadPreview(snap, "DaemonSet", req, d.Summary.DesiredNumberScheduled, d.Template.Containers, out)
	case "pod":
		p := findPod(snap, namespace, name)
		if p == nil {
			return nil, model.ErrPreviewTargetNotFound
		}
		podOwnerPreview(snap, p, out)
	case "node":
		n := findNode(snap, name)
		if n == nil {
			return nil, model.ErrPreviewTargetNotFound
		}
		out.Facts = append(out.Facts, model.NewPhrase(model.PreviewPodsOnNode, map[string]any{"count": activePodsOn(snap, name)}))
		cordoned := n.Spec.Unschedulable
		if action == "cordon" && cordoned {
			out.Warnings = append(out.Warnings, model.NewPhrase(model.PreviewAlreadyCordoned, nil))
		}
		if action == "uncordon" && !cordoned {
			out.Warnings = append(out.Warnings, model.NewPhrase(model.PreviewNotCordoned, nil))
		}
	}
	return out, nil
}

// workloadPreview 工作负载的动作按同形状的改动交给方案那边的三个判断（与方案批准前同一套）：
// 归 Argo 管时会不会被改回（actions.ArgoFor）、归 HPA 管时调的副本数会被改回（actions.HPAFor；资源页只提醒、不拦）、
// 动几个 Pod 与节点放不放得下（actions.ImpactFor）。
// 动作要填的值还没给（副本数、镜像）时用现在的值只为得出 Argo 的判断：git 里该改成什么不给，也不算放不放得下
func workloadPreview(snap *cluster.ClusterSnapshot, targetKind string, req model.OpsPreviewRequest, replicas int32, containers []cluster.ContainerDetail, out *model.OpsPreview) {
	change := model.PlanChange{Target: model.PlanTarget{Kind: targetKind, Namespace: req.Namespace, Name: req.Name}}
	valueGiven := false
	switch req.Action {
	case "scale":
		change.Kind, change.Replicas, valueGiven = model.ChangeScale, &replicas, req.Replicas != nil
		if req.Replicas != nil {
			change.Replicas = req.Replicas
		}
	case "image":
		change.Kind = model.ChangeUpdateImage
		if len(containers) > 0 {
			change.Container, change.Image = containers[0].Name, containers[0].Image
		}
	case "restart":
		change.Kind, valueGiven = model.ChangeRestart, true
	default:
		return
	}
	out.Argo = actions.ArgoFor(snap, change)
	if h := actions.HPAFor(snap, change); h != nil {
		out.Warnings = append(out.Warnings, model.NewPhrase(model.PreviewHPAManaged, map[string]any{"hpa": h.Name, "min": h.MinReplicas, "max": h.MaxReplicas}))
	}
	if out.Argo != nil && !valueGiven {
		out.Argo.GitEdits = []model.PlanGitEdit{}
	}
	if valueGiven {
		out.Impact = actions.ImpactFor(snap, change)
	}
}

// podOwnerPreview Pod 属于谁；属于只有 1 个副本的 Deployment / StatefulSet 时提醒它是唯一的实例，没有控制器时提醒删掉不会再建
func podOwnerPreview(snap *cluster.ClusterSnapshot, p *cluster.Pod, out *model.OpsPreview) {
	ownerKind, ownerName := p.Summary.OwnerKind, p.Summary.OwnerName
	if ownerKind == "" {
		out.Warnings = append(out.Warnings, model.NewPhrase(model.PreviewNoOwner, nil))
		return
	}
	replicas := int32(-1)
	if ownerKind == "ReplicaSet" {
		for i := range snap.ReplicaSets {
			rs := &snap.ReplicaSets[i]
			if rs.Namespace == p.Summary.Namespace && rs.Name == ownerName && rs.OwnerKind == "Deployment" {
				ownerKind, ownerName = rs.OwnerKind, rs.OwnerName
			}
		}
	}
	switch ownerKind {
	case "Deployment":
		if d := findDeployment(snap, p.Summary.Namespace, ownerName); d != nil {
			replicas = d.Summary.Replicas
		}
	case "StatefulSet":
		for i := range snap.StatefulSets {
			s := &snap.StatefulSets[i]
			if s.Summary.Namespace == p.Summary.Namespace && s.Summary.Name == ownerName {
				replicas = s.Summary.Replicas
			}
		}
	}
	owner := map[string]any{"kind": strings.ToLower(ownerKind), "name": ownerName}
	out.Facts = append(out.Facts, model.NewPhrase(model.PreviewOwner, owner))
	if replicas == 1 {
		out.Warnings = append(out.Warnings, model.NewPhrase(model.PreviewOnlyInstance, owner))
	}
}

func findDeployment(snap *cluster.ClusterSnapshot, namespace, name string) *cluster.Deployment {
	for i := range snap.Deployments {
		if snap.Deployments[i].Summary.Namespace == namespace && snap.Deployments[i].Summary.Name == name {
			return &snap.Deployments[i]
		}
	}
	return nil
}

// replicasPreview 现在应有几个、几个就绪；有没就绪的时提醒（重启这类会替换 Pod 的动作）
func replicasPreview(want, ready int32, out *model.OpsPreview) {
	counts := map[string]any{"value": want, "ready": ready}
	out.Facts = append(out.Facts, model.NewPhrase(model.PreviewReplicasNow, counts))
	if ready < want {
		out.Warnings = append(out.Warnings, model.NewPhrase(model.PreviewNotReady, counts))
	}
}

func findStatefulSet(snap *cluster.ClusterSnapshot, namespace, name string) *cluster.StatefulSet {
	for i := range snap.StatefulSets {
		if snap.StatefulSets[i].Summary.Namespace == namespace && snap.StatefulSets[i].Summary.Name == name {
			return &snap.StatefulSets[i]
		}
	}
	return nil
}

func findDaemonSet(snap *cluster.ClusterSnapshot, namespace, name string) *cluster.DaemonSet {
	for i := range snap.DaemonSets {
		if snap.DaemonSets[i].Summary.Namespace == namespace && snap.DaemonSets[i].Summary.Name == name {
			return &snap.DaemonSets[i]
		}
	}
	return nil
}

func findPod(snap *cluster.ClusterSnapshot, namespace, name string) *cluster.Pod {
	for i := range snap.Pods {
		if snap.Pods[i].Summary.Namespace == namespace && snap.Pods[i].Summary.Name == name {
			return &snap.Pods[i]
		}
	}
	return nil
}

func findNode(snap *cluster.ClusterSnapshot, name string) *cluster.Node {
	for i := range snap.Nodes {
		if snap.Nodes[i].Summary.Name == name {
			return &snap.Nodes[i]
		}
	}
	return nil
}

// activePodsOn 节点上还在跑或等着跑的 Pod（已结束的不算）
func activePodsOn(snap *cluster.ClusterSnapshot, node string) int {
	n := 0
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.NodeName == node && !p.IsSucceeded() && !p.IsFailed() {
			n++
		}
	}
	return n
}
