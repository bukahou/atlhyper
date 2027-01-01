package model

import "slices"

// operator_names.go 库里记的「谁」没有名字的写编号，网页的接口交出去时换成邮箱（api/gateway/middleware.NamesForPages）

// WithOperatorNames 「谁做的」换一种写法的副本（页面上没有名字的人写邮箱；库里记的是编号）
func (p *ActionPlan) WithOperatorNames(name func(recorded string) string) *ActionPlan {
	cp := *p
	cp.ApprovedBy = name(p.ApprovedBy)
	cp.Steps = make([]PlanStep, len(p.Steps))
	for i, st := range p.Steps {
		st.Actor = name(st.Actor)
		cp.Steps[i] = st
	}
	return &cp
}

// WithOperatorNames 是谁点的换一种写法的副本（页面上没有名字的人写邮箱；库里记的是编号）
func (i *IncidentInvestigation) WithOperatorNames(name func(recorded string) string) *IncidentInvestigation {
	if i == nil {
		return nil
	}
	cp := *i
	cp.RequestedBy = name(i.RequestedBy)
	cp.History = slices.Clone(i.History)
	for k := range cp.History {
		cp.History[k].RequestedBy = name(cp.History[k].RequestedBy)
	}
	if i.LastFailure != nil {
		f := *i.LastFailure
		f.RequestedBy = name(f.RequestedBy)
		cp.LastFailure = &f
	}
	return &cp
}
