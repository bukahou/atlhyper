package chain

import (
	"cmp"
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// one_cause.go 一个原因弄坏一片、合成一件的几起画在同一条链上：共同的入口由那个组件带着各入口；
// 源头还不知道的，各处并排，都不写成源头

// GroupDetail 把合成一件的另外几起接进来当作链上的几处：源头知道是哪一起的（共同的入口）由它带着别的，
// 别的都接在这一起下面。不是这几种组的原样返回
func GroupDetail(detail *aiops.IncidentDetail) *aiops.IncidentDetail {
	g := detail.CoGroup
	if g == nil || !oneCause(g.Kind) || detail.Root != nil {
		return detail
	}
	out := *detail
	if g.Kind == model.CoGroupKindEntry && !g.Representative {
		if i := slices.IndexFunc(g.Members, func(m aiops.IncidentLinkRef) bool { return m.IncidentID == g.ID }); i >= 0 {
			root := g.Members[i]
			out.Root = &root
		}
		return &out
	}
	known := map[string]bool{detail.ID: true}
	for _, ref := range detail.Impacted {
		known[ref.IncidentID] = true
	}
	out.Impacted = slices.Clone(detail.Impacted)
	for _, m := range g.Members {
		if !known[m.IncidentID] {
			out.Impacted = append(out.Impacted, m)
		}
	}
	return &out
}

func oneCause(kind string) bool {
	return kind == model.CoGroupKindTogether || kind == model.CoGroupKindEntry || kind == model.CoGroupKindDependency
}

// entriesLast 从外面打不开的几处排在后面：几十个入口一起打不开时，不把真正坏了的几处挤掉
func entriesLast(detail *aiops.IncidentDetail) func(a, b string) int {
	if g := detail.CoGroup; g == nil || !oneCause(g.Kind) {
		return func(string, string) int { return 0 }
	}
	rank := func(typ string) int {
		if typ == "ingress" || typ == "external" {
			return 1
		}
		return 0
	}
	return func(a, b string) int { return cmp.Compare(rank(a), rank(b)) }
}

// markTogether 源头还不知道的：这一起与合进来的几处都写成「一起坏的」，不写成源头、跟着坏的
func markTogether(s *model.ChainSpread, detail *aiops.IncidentDetail) {
	g := detail.CoGroup
	if g == nil || g.Kind != model.CoGroupKindTogether || detail.Root != nil {
		return
	}
	inside := map[string]bool{"": false}
	for _, m := range g.Members {
		inside[m.IncidentID] = true
	}
	for i := range s.Rows {
		if r := &s.Rows[i]; r.Role == model.SpreadSource || inside[r.IncidentID] {
			r.Role = model.SpreadTogether
		}
	}
}

// impactedInOrder 接在这一起下面的几起，按开始先后；合成一件的把入口排在后面
func impactedInOrder(detail *aiops.IncidentDetail) []aiops.IncidentLinkRef {
	last := entriesLast(detail)
	return slices.SortedStableFunc(slices.Values(detail.Impacted), func(a, b aiops.IncidentLinkRef) int {
		return cmp.Or(last(a.SubjectType, b.SubjectType), linkedMoment(a).Compare(linkedMoment(b)), cmp.Compare(a.IncidentID, b.IncidentID))
	})
}
