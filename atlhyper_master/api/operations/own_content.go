package operations

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/kube"
)

// AtlHyper 自己的凭据谁都不给看：读 Secret 与 ConfigMap 内容的指令，下发之前按快照判一次，结果交出去之前再判一次。
// 这里是全部指令都经过的一处（页面、AI、MCP）；Station 读之前按现场另判一次，用的是同一个函数（cluster.IsOwnSecret）

// ClusterPresence 集群现在的样子
type ClusterPresence interface {
	// IsClusterOnline 有没有在线的 Station
	IsClusterOnline(clusterID string) bool
	// GetSnapshot 最近的快照；还没收到过时为 nil
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

func readsContent(action string) bool {
	return action == command.ActionGetSecret || action == command.ActionGetConfigMap
}

// refuseOwnContent 要读的是 AtlHyper 自己的凭据、或现在判断不了是不是：不下发。
// 快照里还没有这个对象的照常下发，由 Station 与 withoutOwnContent 判
func (s *CommandService) refuseOwnContent(req *model.CreateCommandRequest) error {
	if !readsContent(req.Action) {
		return nil
	}
	snap, err := s.ownershipSnapshot(req.ClusterID)
	if err != nil {
		return err
	}
	own := false
	if req.Action == command.ActionGetSecret {
		if secret := snap.FindSecret(req.TargetNamespace, req.TargetName); secret != nil {
			own = snap.OwnSecret(secret)
		}
	} else if cm := snap.FindConfigMap(req.TargetNamespace, req.TargetName); cm != nil {
		own = cm.HoldsOwnCredentials()
	}
	if own {
		return fmt.Errorf("%w: %s/%s", model.ErrOwnCredentials, req.TargetNamespace, req.TargetName)
	}
	return nil
}

// ownershipSnapshot 判断是不是 AtlHyper 自己的用的快照；读不到、还没收到过时返回 ErrOwnershipUnknown
func (s *CommandService) ownershipSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	snap, err := s.presence.GetSnapshot(clusterID)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", model.ErrOwnershipUnknown, err)
	}
	if snap == nil {
		return nil, model.ErrOwnershipUnknown
	}
	return snap, nil
}

// withoutOwnContent 结果交出去之前按读出来的键再判一次（下发时快照里可能还没有这个对象）：是 AtlHyper 自己的凭据就不交出去
func (s *CommandService) withoutOwnContent(req *model.CreateCommandRequest, res *command.Result) *command.Result {
	if !readsContent(req.Action) || res == nil || !res.Success || res.Output == "" {
		return res
	}
	withheld := func(code, why string) *command.Result {
		out := *res
		out.Success, out.Output, out.Code, out.Error = false, "", code, why
		return &out
	}
	var values map[string]string
	if err := json.Unmarshal([]byte(res.Output), &values); err != nil {
		return withheld(command.CodeFailed, "内容解析不了")
	}
	own := cluster.ValuesHoldOwnCredentials(values)
	if req.Action == command.ActionGetSecret && !own {
		snap, err := s.ownershipSnapshot(req.ClusterID)
		if err != nil {
			return withheld(command.CodeFailed, err.Error())
		}
		secret := snap.FindSecret(req.TargetNamespace, req.TargetName)
		if secret == nil {
			secret = &cluster.Secret{CommonMeta: kube.CommonMeta{Namespace: req.TargetNamespace, Name: req.TargetName}}
		}
		current := *secret
		current.DataKeys = slices.Collect(maps.Keys(values))
		own = snap.OwnSecret(&current)
	}
	if own {
		return withheld(command.CodeWithheld, model.ErrOwnCredentials.Error())
	}
	return res
}
