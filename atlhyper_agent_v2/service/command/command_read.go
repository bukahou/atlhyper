// command_read.go 读一个对象的指令：Pod 日志、ConfigMap、Secret。

package command

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"AtlHyper/atlhyper_agent_v2/model"
	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// handleGetLogs 处理获取日志指令
func (s *commandService) handleGetLogs(ctx context.Context, cmd *command.Command) (string, error) {
	var params command.GetLogsParams
	if cmd.Params != nil {
		if err := s.parseParams(cmd.Params, &params); err != nil {
			return "", fmt.Errorf("invalid log params: %w", err)
		}
	}

	// 强制 tailLines 范围（Master 已拒绝超出的请求；这里兜底，与 Master 的上限一致）
	const maxTailLines int64 = 1000
	if params.TailLines <= 0 {
		params.TailLines = 100
	}
	if params.TailLines > maxTailLines {
		params.TailLines = maxTailLines
	}

	// Container 为空时自动选择主容器（避免多容器 Pod 报错）
	if params.Container == "" {
		pod, err := s.podRepo.Get(ctx, cmd.Namespace, cmd.Name)
		if err == nil && len(pod.Containers) > 0 {
			for _, c := range pod.Containers {
				if !model_v3.IsSidecarContainer(c.Name) {
					params.Container = c.Name
					break
				}
			}
			if params.Container == "" {
				params.Container = pod.Containers[0].Name
			}
		}
	}

	return s.podRepo.GetLogs(ctx, cmd.Namespace, cmd.Name, model.LogOptions{
		Container:    params.Container,
		TailLines:    params.TailLines,
		SinceSeconds: params.SinceSeconds,
		Timestamps:   params.Timestamps,
		Previous:     params.Previous,
	})
}

// errOwnCredentials 内容是 AtlHyper 自己的凭据，谁都不给看
var errOwnCredentials = errors.New("内容是 AtlHyper 自己的凭据，不给看")

// handleGetConfigMap 处理获取 ConfigMap 数据指令；里面有 AtlHyper 自己的凭据的整份不给
func (s *commandService) handleGetConfigMap(ctx context.Context, cmd *command.Command) (map[string]string, error) {
	if cmd.Namespace == "" || cmd.Name == "" {
		return nil, fmt.Errorf("%w: namespace and name are required", errInvalidParams)
	}
	values, err := s.genericRepo.GetConfigMapData(ctx, cmd.Namespace, cmd.Name)
	if err != nil {
		return nil, err
	}
	if cluster.ValuesHoldOwnCredentials(values) {
		return nil, errOwnCredentials
	}
	return values, nil
}

// handleGetSecret 处理获取 Secret 数据指令；AtlHyper 自己用的不给（执行方自己判，不假设 Master 已经拦过）
func (s *commandService) handleGetSecret(ctx context.Context, cmd *command.Command) (map[string]string, error) {
	if cmd.Namespace == "" || cmd.Name == "" {
		return nil, fmt.Errorf("%w: namespace and name are required", errInvalidParams)
	}
	secret, values, err := s.genericRepo.GetSecretContent(ctx, cmd.Namespace, cmd.Name)
	if err != nil {
		return nil, err
	}
	pods, err := s.genericRepo.ListPodSpecs(ctx, cmd.Namespace)
	if err != nil {
		return nil, fmt.Errorf("判断不了这个 Secret 是不是 AtlHyper 自己的，不给看: 读 Pod: %w", err)
	}
	own, err := cluster.IsOwnSecret(secret, cluster.OwnSecretScope{StationNamespace: s.ownNamespace, Pods: pods, Keys: s.envKeysIn(ctx, cmd.Namespace)})
	switch {
	case err != nil:
		return nil, fmt.Errorf("判断不了这个 Secret 是不是 AtlHyper 自己的，不给看: %w", err)
	case own:
		return nil, errOwnCredentials
	}
	return values, nil
}

// envKeysIn 现场读一个 ConfigMap / Secret 有哪些键；引用着却没有这个对象（写了可选）的没有键
func (s *commandService) envKeysIn(ctx context.Context, namespace string) cluster.EnvKeys {
	return func(kind, name string) ([]string, error) {
		var values map[string]string
		var err error
		if kind == cluster.EnvFromSecret {
			_, values, err = s.genericRepo.GetSecretContent(ctx, namespace, name)
		} else {
			values, err = s.genericRepo.GetConfigMapData(ctx, namespace, name)
		}
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return slices.Collect(maps.Keys(values)), err
	}
}
