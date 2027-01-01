package tools

import (
	"fmt"

	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/testtools"
)

// withActualKindHint 按某个类型查不到时，在退回的话里说清这个名字是谁：是一个 Pod 的说归谁管、按实际的类型再查
// （模型常拿 Pod 名当 Deployment 名查）；是别的工作负载、链路里的服务名或 K8s Service 名的说对到谁；都不是的给最像的几个。
// 读不到快照、不是工作负载这几类、命名空间里什么都没有的原样返回（名单里的命名空间由底座答「查不到」、不带提示，
// 不存在的命名空间也不带，两者无从区分）
func withActualKindHint(err error, snapshots SnapshotReader, clusterID string, p queryClusterParams, hidden testtools.List) error {
	snap := snapshotOf(snapshots, clusterID)
	if snap == nil || p.Namespace == "" || p.Name == "" || !hasNamespace(snap, p.Namespace) {
		return err
	}
	scope, ok := changes.PodScopeOf(snap, p.Namespace, p.Name)
	if !ok {
		if hint := nameHint(snap, p.Kind, p.Namespace, p.Name, hidden); hint != "" {
			return fmt.Errorf("%w（%s）", err, hint)
		}
		return err
	}
	if p.Kind == "Pod" {
		return err
	}
	hint := fmt.Sprintf("没有 %s %s/%s；这个名字是 Pod %s/%s", p.Kind, p.Namespace, p.Name, p.Namespace, p.Name)
	switch top := scope.Top(); {
	case top == nil:
		hint += "，没有属主"
	case scope.Custom():
		hint += fmt.Sprintf("，由 %s %s/%s（自定义资源，不在可查的类型里）管理：查 Pod 本身（kind=Pod）", top.Kind, p.Namespace, top.Name)
	case cluster.IsBuiltinKind(top.Kind):
		hint += fmt.Sprintf("，由 %s %s/%s 管理：按这个类型和名字查", top.Kind, p.Namespace, top.Name)
	}
	return fmt.Errorf("%w（%s）", err, hint)
}

// hasNamespace 快照里这个命名空间有没有工作负载或 Pod
func hasNamespace(snap *cluster.ClusterSnapshot, namespace string) bool {
	for i := range snap.Pods {
		if snap.Pods[i].Summary.Namespace == namespace {
			return true
		}
	}
	for _, w := range visibleWorkloads(snap, testtools.List{}) {
		if w.Namespace == namespace {
			return true
		}
	}
	return false
}
