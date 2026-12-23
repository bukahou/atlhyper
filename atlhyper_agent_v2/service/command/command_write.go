// command_write.go 会改集群的指令：扩缩容、重启、换镜像、改资源、封锁节点、删除。

package command

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/model_v3/command"
)

// handleScale 处理扩缩容指令
func (s *commandService) handleScale(ctx context.Context, cmd *command.Command) error {
	var params command.ScaleParams
	if err := command.ParseParamsStrict(cmd.Params, &params); err != nil {
		return fmt.Errorf("invalid scale params: %w", err)
	}
	if err := params.Validate(); err != nil {
		return fmt.Errorf("invalid scale params: %w", err)
	}

	return s.genericRepo.ScaleWorkload(ctx, cmd.Kind, cmd.Namespace, cmd.Name, *params.Replicas, cmd.Guard())
}

// handleRestart 处理重启指令
func (s *commandService) handleRestart(ctx context.Context, cmd *command.Command) error {
	return s.genericRepo.RestartWorkload(ctx, cmd.Kind, cmd.Namespace, cmd.Name, cmd.Guard())
}

// handleUpdateImage 处理更新镜像指令
func (s *commandService) handleUpdateImage(ctx context.Context, cmd *command.Command) error {
	var params command.UpdateImageParams
	if err := command.ParseParamsStrict(cmd.Params, &params); err != nil {
		return fmt.Errorf("invalid update_image params: %w", err)
	}
	if err := params.Validate(); err != nil {
		return fmt.Errorf("invalid update_image params: %w", err)
	}

	return s.genericRepo.UpdateWorkloadImage(ctx, cmd.Kind, cmd.Namespace, cmd.Name, params.Container, params.Image, cmd.Guard())
}

// handleSetResources 改容器的 requests / limits（目前只支持 Deployment）
func (s *commandService) handleSetResources(ctx context.Context, cmd *command.Command) error {
	var params command.SetResourcesParams
	if err := command.ParseParamsStrict(cmd.Params, &params); err != nil {
		return fmt.Errorf("invalid set_resources params: %w", err)
	}
	if err := params.Validate(); err != nil {
		return fmt.Errorf("invalid set_resources params: %w", err)
	}
	return s.genericRepo.SetWorkloadResources(ctx, cmd.Kind, cmd.Namespace, cmd.Name, params.Container, params.Requests, params.Limits, cmd.Guard())
}

// handleCordon 处理封锁节点指令
func (s *commandService) handleCordon(ctx context.Context, cmd *command.Command) error {
	return s.genericRepo.CordonNode(ctx, cmd.Name, cmd.Guard())
}

// handleUncordon 处理解封节点指令
func (s *commandService) handleUncordon(ctx context.Context, cmd *command.Command) error {
	return s.genericRepo.UncordonNode(ctx, cmd.Name, cmd.Guard())
}

// handleDelete 处理通用删除指令
func (s *commandService) handleDelete(ctx context.Context, cmd *command.Command) error {
	// 只实现了删 Pod（Master 下发前已校验，执行方按同一条规则再核对一次）
	if err := command.ValidateDeleteKind(cmd.Kind); err != nil {
		return err
	}
	var params struct {
		GracePeriodSeconds *int64 `json:"gracePeriodSeconds,omitempty"`
		Force              bool   `json:"force,omitempty"`
	}
	if cmd.Params != nil {
		if err := s.parseParams(cmd.Params, &params); err != nil {
			return fmt.Errorf("invalid delete params: %w", err)
		}
	}

	opts := model.DeleteOptions{
		GracePeriodSeconds: params.GracePeriodSeconds,
		Force:              params.Force,
	}

	return s.genericRepo.DeletePod(ctx, cmd.Namespace, cmd.Name, opts, cmd.Guard())
}
