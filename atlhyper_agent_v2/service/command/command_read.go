// command_read.go 读一个对象的指令：Pod 日志、ConfigMap、Secret。

package command

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_agent_v2/model"
	model_v3 "AtlHyper/model_v3"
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

// handleGetConfigMap 处理获取 ConfigMap 数据指令
func (s *commandService) handleGetConfigMap(ctx context.Context, cmd *command.Command) (map[string]string, error) {
	if cmd.Namespace == "" || cmd.Name == "" {
		return nil, fmt.Errorf("%w: namespace and name are required", errInvalidParams)
	}
	return s.genericRepo.GetConfigMapData(ctx, cmd.Namespace, cmd.Name)
}

// handleGetSecret 处理获取 Secret 数据指令
func (s *commandService) handleGetSecret(ctx context.Context, cmd *command.Command) (map[string]string, error) {
	if cmd.Namespace == "" || cmd.Name == "" {
		return nil, fmt.Errorf("%w: namespace and name are required", errInvalidParams)
	}
	return s.genericRepo.GetSecretData(ctx, cmd.Namespace, cmd.Name)
}
