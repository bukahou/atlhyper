// own_workload.go 写之前看目标是不是 AtlHyper 自己的工作负载。

package command

import (
	"context"
	"errors"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// errOwnWorkload 目标是 AtlHyper 自己的工作负载，这个动作不对它做
var errOwnWorkload = errors.New("是 AtlHyper 自己的工作负载：镜像与副本数去部署清单里改，未执行")

// refuseOwnWorkload 换镜像、改副本数之前按现场判一次目标是不是 AtlHyper 自己的（执行方自己判，不假设 Master 已经拦过）；
// 判断不了的不执行
func (s *commandService) refuseOwnWorkload(ctx context.Context, cmd *command.Command) error {
	if !command.RefusedOnOwnWorkload(cmd.Action) {
		return nil
	}
	pod, err := s.genericRepo.GetWorkloadPod(ctx, cmd.Kind, cmd.Namespace, cmd.Name)
	if err != nil {
		return err
	}
	scope := cluster.OwnScope{StationNamespace: s.ownNamespace, Keys: s.programKeysIn(ctx, cmd.Namespace)}
	if cmd.Namespace == s.ownNamespace { // 只有自己的命名空间要看别的 Pod
		if scope.Pods, err = s.genericRepo.ListPodSpecs(ctx, cmd.Namespace); err != nil {
			return fmt.Errorf("判断不了是不是 AtlHyper 自己的工作负载，未执行: 读 Pod: %w", err)
		}
	}
	own, err := cluster.IsOwnWorkload(cmd.Namespace, []*cluster.Pod{pod}, scope)
	switch {
	case err != nil:
		return fmt.Errorf("判断不了是不是 AtlHyper 自己的工作负载，未执行: %w", err)
	case own:
		return errOwnWorkload
	}
	return nil
}

// programKeysIn 同 envKeysIn。没给 Station 读 Secret 的权限时，别的命名空间里整份引入的 Secret 按没有自己的变量算：
// 不然那里凡是整份引入 Secret 的应用都改不了；变量单项写着的、整份引入 ConfigMap 的不受影响，照样认得出
func (s *commandService) programKeysIn(ctx context.Context, namespace string) cluster.EnvKeys {
	keys := s.envKeysIn(ctx, namespace)
	return func(kind, name string) ([]string, error) {
		names, err := keys(kind, name)
		if kind == cluster.EnvFromSecret && namespace != s.ownNamespace && apierrors.IsForbidden(err) {
			return nil, nil
		}
		return names, err
	}
}
