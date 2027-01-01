// search.go 给全站搜索与别处引用用的：按名字找错误，取一种错误的简介与名字。

package errorgroups

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master/shared/model"
)

// maxSearchGroups ⌘K 搜索最多在多少种里找（最近出现的在前）
const maxSearchGroups = 1000

// SearchCandidates ⌘K 搜索用：库里记着的错误种类（只要名目，不查次数）
func (s *Service) SearchCandidates(ctx context.Context, clusterID string) ([]model.ErrorGroupBrief, error) {
	groups, err := s.repo.ListGroups(ctx, clusterID, maxSearchGroups)
	if err != nil {
		return nil, fmt.Errorf("读错误种类: %w", err)
	}
	// 分法改之前记下的、现在已分成几种的那一行不再列（列现在的几种）
	split := map[string]bool{}
	for _, g := range groups {
		if g.LegacyFingerprint != "" {
			split[g.LegacyFingerprint] = true
		}
	}
	out := make([]model.ErrorGroupBrief, 0, len(groups))
	for _, g := range groups {
		if isLegacyRow(g) && split[g.Fingerprint] {
			continue
		}
		out = append(out, model.ErrorGroupBrief{Fingerprint: g.Fingerprint, Service: g.Service, Namespace: g.Namespace, Environment: g.Environment,
			Type: g.ErrorType, Operation: g.Operation, Call: g.Peer != ""})
	}
	return out, nil
}

// GroupBrief 库里记着的一种错误的名目（告警条件盯的对象要写出它是哪一种）；库里没有这一种时 found = false。
// 旧指纹那一行已过保留期时按现在分成的几种里最近出现的写（不写环境：旧指纹是几个环境合起来的）
func (s *Service) GroupBrief(ctx context.Context, clusterID, fingerprint string) (*model.ErrorGroupBrief, bool, error) {
	g, found, err := s.storedOrSuccessor(ctx, clusterID, fingerprint)
	if err != nil {
		return nil, false, err
	}
	if !found {
		return nil, false, nil
	}
	env := g.Environment
	if g.Fingerprint != fingerprint {
		env = ""
	}
	return &model.ErrorGroupBrief{Fingerprint: fingerprint, Service: g.Service, Namespace: g.Namespace, Environment: env, Type: g.ErrorType,
		Operation: g.Operation, Call: g.Peer != "", Peer: g.Peer, Method: g.Method, StatusCode: g.StatusCode, Regrouped: Regrouped(g)}, true, nil
}

// ErrorGroupName 一种错误在 AI 步骤里写的名字（model.ErrorGroupBrief.StepTargetName）；库里没有或读失败时 ok = false
func (s *Service) ErrorGroupName(ctx context.Context, clusterID, fingerprint string) (string, bool) {
	b, found, err := s.GroupBrief(ctx, clusterID, fingerprint)
	if err != nil {
		log.Warn("读错误种类的名字失败", "cluster", clusterID, "fingerprint", fingerprint, "err", err)
		return "", false
	}
	if !found {
		return "", false
	}
	return b.StepTargetName(), true
}
