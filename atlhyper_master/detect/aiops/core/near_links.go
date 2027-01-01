package core

import (
	"maps"
	"slices"

	"AtlHyper/atlhyper_master/detect/aiops/grouping"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// near_links.go 源头早就开着的那几起，与它们前后脚坏的上游（aiops.IncidentLink.NearIncidentID）：只给通知用，不落库

// holdNear 照旧归着的（holdLinks），近处的那个上游还没好时也照旧
func (s *linkState) holdNear(clusterID string, next map[string]grouping.Link, candidates []grouping.Candidate) {
	s.mu.Lock()
	defer s.mu.Unlock()
	open := make(map[string]bool, len(candidates))
	for _, c := range candidates {
		open[c.IncidentID] = true
	}
	for incidentID, link := range next {
		old, ok := s.current[clusterID][incidentID]
		if ok && link.NearIncidentID == "" && old.RootIncidentID == link.RootIncidentID && open[old.NearIncidentID] {
			link.NearIncidentID = old.NearIncidentID
			next[incidentID] = link
		}
	}
}

// moveNear 源头没变、近处的那个上游变了的：记下并返回（只发给订阅者，不落库）
func (s *linkState) moveNear(clusterID string, next map[string]grouping.Link) []aiops.IncidentLink {
	s.mu.Lock()
	defer s.mu.Unlock()
	var moved []aiops.IncidentLink
	for _, incidentID := range slices.Sorted(maps.Keys(next)) {
		link := next[incidentID]
		if now, ok := s.current[clusterID][incidentID]; ok && now.NearIncidentID != link.NearIncidentID {
			now.NearIncidentID = link.NearIncidentID
			s.current[clusterID][incidentID] = now
			moved = append(moved, now)
		}
	}
	return moved
}
