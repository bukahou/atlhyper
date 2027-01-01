package probes

import (
	"context"
	"fmt"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// ProbeCriteria 一个域名打开哪个地址、怎样算没打开（调查的上下文写检测目标用）：配置过的取库里的，否则默认值；
// 读不出配置时报错（⛔ 不当成默认值）
func (s *Service) ProbeCriteria(ctx context.Context, clusterID, host string) (model.ProbeCriteria, error) {
	if !validHost(host) {
		return model.ProbeCriteria{}, fmt.Errorf("%w：域名不合格", ErrInvalidParams)
	}
	stored, err := s.stored(ctx, clusterID)
	if err != nil {
		return model.ProbeCriteria{}, err
	}
	return criteriaOf(s.ruleFor(ctx, clusterID, host, stored)), nil
}

func criteriaOf(r rule) model.ProbeCriteria {
	return model.ProbeCriteria{Target: r.target, Configured: r.configured, ClientErrorUnverified: r.verifiedFrom.IsZero()}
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

func sortedHosts(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for h := range set {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

func boolSet[V any](m map[string]V) map[string]bool {
	out := make(map[string]bool, len(m))
	for k := range m {
		out[k] = true
	}
	return out
}
