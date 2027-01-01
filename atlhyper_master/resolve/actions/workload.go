package actions

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"time"

	"AtlHyper/model_v3/cluster"
)

// 回到上一次的镜像定不出镜像的两种原因（建方案与交报告时的核对按 errors.Is 认）
var (
	errRollbackNotFirst  = errors.New("只能回滚第一个容器（版本历史里只记了它的镜像）")
	errRollbackNoHistory = errors.New("名下的 ReplicaSet 里没有别的镜像")
)

// workload 方案改的对象在快照里的样子：三种工作负载统一成同一组口径（改前的值、现在的值、达标判断都按它）
type workload struct {
	kind, namespace, name string
	// uid / createdAt 是哪一个对象（同名删掉重建后不同）：UID 旧版 Agent 不带时为空串
	uid       string
	createdAt time.Time
	// generation 对象的 metadata.generation（下发写指令时填进期望，Agent 写之前比对）：旧版 Agent 不带时为 0
	generation int64
	// observedGeneration 控制器处理到的代数：比 generation 旧时，下面几个计数还是改动之前的
	observedGeneration int64
	template           *cluster.PodTemplate
	// replicas 设的副本数；DaemonSet 没有（每个合适的节点一个，不能扩缩）
	replicas *int32
	// want 应有几个；available / updated / unavailable 与 Deployment 状态里的同名字段同一个意思
	want, available, updated, unavailable int32
	// strategy Deployment 的更新策略（算滚动时同时多出几个）；别的类型为 nil
	strategy *cluster.DeploymentStrategy
	// labels / annotations 认它归不归 Argo 管
	labels, annotations map[string]string
	// managers 谁写过它、各管着哪几个会被方案改的字段（旧版 Agent 不报字段）
	managers []cluster.FieldManager
}

// findWorkload 快照里的这个对象；不在时为 nil
func findWorkload(snap *cluster.ClusterSnapshot, kind, ns, name string) *workload {
	if snap == nil {
		return nil
	}
	switch kind {
	case "Deployment":
		for i := range snap.Deployments {
			if d := &snap.Deployments[i]; d.Summary.Namespace == ns && d.Summary.Name == name {
				r := d.Summary.Replicas
				if d.Spec.Replicas != nil {
					r = *d.Spec.Replicas
				}
				return &workload{kind: kind, namespace: ns, name: name, uid: d.Summary.UID, createdAt: d.Summary.CreatedAt, generation: d.Summary.Generation, observedGeneration: d.Status.ObservedGeneration, template: &d.Template, replicas: &r, strategy: d.Spec.Strategy,
					labels: d.Labels, annotations: d.Annotations, managers: d.FieldManagers,
					want: d.Summary.Replicas, available: d.Summary.Available, updated: d.Summary.Updated, unavailable: d.Summary.Unavailable}
			}
		}
	case "StatefulSet":
		for i := range snap.StatefulSets {
			if s := &snap.StatefulSets[i]; s.Summary.Namespace == ns && s.Summary.Name == name {
				r := s.Summary.Replicas
				if s.Spec.Replicas != nil {
					r = *s.Spec.Replicas
				}
				// StatefulSet 的状态里没有「不可用」：按换到新模板且可用的个数判
				return &workload{kind: kind, namespace: ns, name: name, uid: s.Summary.UID, createdAt: s.Summary.CreatedAt, generation: s.Summary.Generation, observedGeneration: s.Status.ObservedGeneration, template: &s.Template, replicas: &r,
					labels: s.Labels, annotations: s.Annotations, managers: s.FieldManagers, want: r, available: s.Summary.Available, updated: s.Summary.Updated}
			}
		}
	case "DaemonSet":
		for i := range snap.DaemonSets {
			if d := &snap.DaemonSets[i]; d.Summary.Namespace == ns && d.Summary.Name == name {
				return &workload{kind: kind, namespace: ns, name: name, uid: d.Summary.UID, createdAt: d.Summary.CreatedAt, generation: d.Summary.Generation, observedGeneration: d.Status.ObservedGeneration, template: &d.Template,
					labels: d.Labels, annotations: d.Annotations, managers: d.FieldManagers, want: d.Summary.DesiredNumberScheduled, available: d.Summary.NumberAvailable,
					updated: d.Summary.UpdatedNumberScheduled, unavailable: d.Summary.NumberUnavailable}
			}
		}
	}
	return nil
}

func (w *workload) container(name string) *cluster.ContainerDetail {
	for i := range w.template.Containers {
		if c := &w.template.Containers[i]; c.Name == name {
			return c
		}
	}
	return nil
}

// hasSidecar 这个名字是不是它的 sidecar（不在主容器里，改不了）
func (w *workload) hasSidecar(name string) bool {
	return slices.ContainsFunc(w.template.Sidecars, func(c cluster.ContainerDetail) bool { return c.Name == name })
}

// previousImage 回到上一次的镜像：Deployment 名下的 ReplicaSet 按版本号从新到旧，第一个镜像与现在不同的。
// 历史里只记了模板第一个容器的镜像，所以只能回滚第一个容器
func previousImage(snap *cluster.ClusterSnapshot, ns, name, container string) (string, error) {
	w := findWorkload(snap, "Deployment", ns, name)
	if w == nil {
		return "", fmt.Errorf("快照里没有 Deployment %s/%s", ns, name)
	}
	if len(w.template.Containers) == 0 || w.template.Containers[0].Name != container {
		return "", fmt.Errorf("%w，收到 %q", errRollbackNotFirst, container)
	}
	current := w.template.Containers[0].Image
	type version struct {
		revision int
		image    string
	}
	var history []version
	for i := range snap.ReplicaSets {
		rs := &snap.ReplicaSets[i]
		if rs.Namespace != ns || rs.OwnerKind != "Deployment" || rs.OwnerName != name || rs.Image == "" {
			continue
		}
		if n, err := strconv.Atoi(rs.Revision); err == nil {
			history = append(history, version{n, rs.Image})
		}
	}
	sort.Slice(history, func(i, j int) bool { return history[i].revision > history[j].revision })
	for _, v := range history {
		if v.image != current {
			return v.image, nil
		}
	}
	return "", fmt.Errorf("%w（现在是 %s）", errRollbackNoHistory, current)
}
