package probes

import (
	"context"
	"fmt"
	"sort"
	"time"

	"AtlHyper/model_v3/probe"
)

// EffectiveTarget 一个域名生效的探测配置（调查的上下文写检测目标用）：配置过的取库里的，否则默认值；读不出配置时报错（⛔ 不当成默认值）
func (s *Service) EffectiveTarget(ctx context.Context, clusterID, host string) (probe.Target, error) {
	if !validHost(host) {
		return probe.Target{}, fmt.Errorf("%w：域名不合格", ErrInvalidParams)
	}
	stored, err := s.stored(ctx, clusterID)
	if err != nil {
		return probe.Target{}, err
	}
	return effectiveTarget(host, stored), nil
}

// ProbeHostKnown 这个集群认不认得这个域名：在路由里，或配置过（路由删了的旧配置也算）
func (s *Service) ProbeHostKnown(ctx context.Context, clusterID, host string) (bool, error) {
	domains, err := s.domains(ctx, clusterID)
	if err != nil {
		return false, err
	}
	if domains[host] {
		return true, nil
	}
	stored, err := s.stored(ctx, clusterID)
	if err != nil {
		return false, err
	}
	_, ok := stored[host]
	return ok, nil
}

// ValidHost 域名合不合格（不带端口、不带通配，与配置、曲线的校验同一个）
func ValidHost(host string) bool { return validHost(host) }

// SeriesBucketFor 看最近 span 按多宽一格：探测页曲线的几档里第一个回看不短于 span 的那一档的格宽（格数都在 Agent 的上限内）；
// 比最长一档还长时按最长一档
func SeriesBucketFor(span time.Duration) time.Duration {
	type tier struct{ since, bucket time.Duration }
	tiers := make([]tier, 0, len(seriesWindows))
	for _, w := range seriesWindows {
		tiers = append(tiers, tier{w.since, w.bucket})
	}
	sort.Slice(tiers, func(i, j int) bool { return tiers[i].since < tiers[j].since })
	for _, t := range tiers {
		if span <= t.since {
			return t.bucket
		}
	}
	return tiers[len(tiers)-1].bucket
}
