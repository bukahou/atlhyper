package incidents

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// withWeekSummary 最近 7 天的几件：查清几件、一半多久之内好、最常见的是哪一种
func withWeekSummary(out *model.IncidentsOverview, week []*aiops.Incident, causes map[string]model.IncidentCause) {
	var lasted []int64
	kinds := map[string]int{}
	for _, inc := range week {
		if state := causes[inc.ID].State; state == model.InvestigationStateFound || state == model.InvestigationStatePartial {
			out.Known7d++
		}
		if r := inc.Recovery(); r.Recovered && !r.Lost && !r.NewUsual && activeOf(inc) > 0 {
			lasted = append(lasted, activeOf(inc))
		}
		if kind := kindOfIncident(inc); kind != "" {
			kinds[kind]++
		}
	}
	if len(lasted) > 0 {
		slices.Sort(lasted)
		out.MedianSeconds = &lasted[len(lasted)/2]
	}
	for kind, n := range kinds {
		if n >= 2 && (out.Common == nil || n > out.Common.Count || n == out.Common.Count && kind < out.Common.Kind) {
			out.Common = &model.CommonIncident{Kind: kind, Count: n}
		}
	}
}

func kindOfIncident(inc *aiops.Incident) string {
	switch {
	case inc.CoGroup != nil && inc.CoGroup.Kind == model.CoGroupKindRelease:
		return model.IncidentKindRelease
	case inc.CoGroup != nil && inc.CoGroup.Shared != nil && inc.CoGroup.Shared.Source, inc.CoGroup != nil && inc.CoGroup.Kind == model.CoGroupKindTogether:
		return inc.CoGroup.Kind
	case inc.What == nil, inc.What.Kind == aiops.WhatSignal, inc.What.Kind == aiops.WhatNoOwnSignal:
		return ""
	case inc.What.Kind == aiops.WhatRollout:
		return model.IncidentKindRelease
	}
	return inc.What.Kind
}
