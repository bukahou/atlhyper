package model

import (
	"cmp"
	"math"
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// IncidentFoldMember 事件列表上合成一行的一起
type IncidentFoldMember struct {
	aiops.IncidentLinkRef
	// AfterSeconds 比这一行的那一起晚开始多久；同一刻、更早的为 0
	AfterSeconds int `json:"afterSeconds"`
	// Source 它是源头：别的是受它影响，或几个入口都要经过它
	Source bool `json:"source"`
}

// FoldedOf 和这一起合成一行的几起，它自己是第一个，其余早开始的在前；没有别的时为 nil。
// 是组的代表时有组里的各起，是源头时有受它影响的各起，两边都有的只列一次
func FoldedOf(inc *aiops.Incident) []IncidentFoldMember {
	var others []aiops.IncidentLinkRef
	if inc.CoGroup != nil && inc.CoGroup.Representative {
		others = append(others, inc.CoGroup.Members...)
	}
	seen := map[string]bool{inc.ID: true}
	out := []IncidentFoldMember{{Source: len(inc.Impacted) > 0 || inc.CoGroup != nil && inc.CoGroup.Kind == CoGroupKindEntry,
		IncidentLinkRef: aiops.IncidentLinkRef{IncidentID: inc.ID, Subject: inc.Subject, SubjectType: inc.SubjectType, SubjectNamespace: inc.SubjectNamespace, SubjectName: inc.SubjectName,
			State: inc.State, Severity: inc.Severity, StartedAt: inc.StartedAt, What: inc.What}}}
	for _, m := range append(others, inc.Impacted...) {
		if seen[m.IncidentID] {
			continue
		}
		seen[m.IncidentID] = true
		out = append(out, IncidentFoldMember{IncidentLinkRef: m, AfterSeconds: max(0, int(math.Round(m.StartedAt.Sub(inc.StartedAt).Seconds())))})
	}
	if len(out) == 1 {
		return nil
	}
	slices.SortStableFunc(out[1:], func(a, b IncidentFoldMember) int {
		return cmp.Compare(a.StartedAt.UnixMilli(), b.StartedAt.UnixMilli())
	})
	return out
}
