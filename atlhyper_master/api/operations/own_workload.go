package operations

import (
	"fmt"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/command"
)

// refuseOwn 下发之前核对这条指令碰不碰 AtlHyper 自己的：凭据不给看，镜像与副本数不给改
func (s *CommandService) refuseOwn(req *model.CreateCommandRequest) error {
	if err := s.refuseOwnContent(req); err != nil {
		return err
	}
	return s.refuseOwnWorkload(req)
}

// refuseOwnWorkload 要换镜像、改副本数的是 AtlHyper 自己的工作负载、或现在判断不了是不是：不下发。
// 这里是全部指令都经过的一处（页面的操作、方案的执行与改回去）；快照里还没有这个对象的照常下发，由 Station 按现场判
func (s *CommandService) refuseOwnWorkload(req *model.CreateCommandRequest) error {
	if !command.RefusedOnOwnWorkload(req.Action) {
		return nil
	}
	snap, err := s.ownershipSnapshot(req.ClusterID)
	if err != nil {
		return err
	}
	if own, _ := snap.OwnWorkload(req.TargetKind, req.TargetNamespace, req.TargetName); own {
		return fmt.Errorf("%w: %s %s/%s", model.ErrOwnWorkload, req.TargetKind, req.TargetNamespace, req.TargetName)
	}
	return nil
}
