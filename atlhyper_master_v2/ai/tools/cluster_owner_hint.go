package tools

import (
	"fmt"

	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/model_v3/cluster"
)

// withActualKindHint 按某个类型查不到、而同一个名字是一个 Pod 时，在退回的话里说清它是 Pod、归谁管，按实际的类型再查
// （模型常拿 Pod 名当 Deployment 名查）。读不到快照或名字不是 Pod 时原样返回
func withActualKindHint(err error, snapshots SnapshotReader, clusterID string, p queryClusterParams) error {
	if snapshots == nil || p.Kind == "Pod" || p.Namespace == "" || p.Name == "" {
		return err
	}
	snap, serr := snapshots.GetSnapshot(clusterID)
	if serr != nil || snap == nil {
		return err
	}
	scope, ok := changes.PodScopeOf(snap, p.Namespace, p.Name)
	if !ok {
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
