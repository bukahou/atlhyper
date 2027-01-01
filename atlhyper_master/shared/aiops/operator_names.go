package aiops

// WithOperatorNames 「谁做的」换一种写法的副本（页面上没有名字的人写邮箱；库里记的是编号）。不改原对象（可能来自共享缓存）
func (inc *Incident) WithOperatorNames(name func(recorded string) string) *Incident {
	cp := *inc
	cp.Owner = inc.Owner.WithName(name)
	if inc.PlanRecovery != nil {
		rec := *inc.PlanRecovery
		rec.ApprovedBy = make([]string, len(inc.PlanRecovery.ApprovedBy))
		for i, who := range inc.PlanRecovery.ApprovedBy {
			rec.ApprovedBy[i] = name(who)
		}
		cp.PlanRecovery = &rec
	}
	return &cp
}

// WithName 处理人的名字换一种写法的副本；没有处理人为 nil
func (o *IncidentOwner) WithName(name func(recorded string) string) *IncidentOwner {
	if o == nil {
		return nil
	}
	cp := *o
	cp.Name = name(o.Name)
	return &cp
}

// WithOperatorNames 同上，详情里还有时间线的操作人与转交对象、谁认作了新的平时。
// 时间线的原文（Timeline）照库里的，页面不拿它写名字
func (d *IncidentDetail) WithOperatorNames(name func(recorded string) string) *IncidentDetail {
	cp := *d
	cp.Incident = *d.Incident.WithOperatorNames(name)
	if d.TimelineView != nil {
		cp.TimelineView = make([]IncidentTimelineItem, len(d.TimelineView))
		for i, it := range d.TimelineView {
			it.Actor, it.Target = name(it.Actor), name(it.Target)
			cp.TimelineView[i] = it
		}
	}
	if d.NewUsual != nil {
		n := *d.NewUsual
		n.AcceptedBy, n.UndoneBy = name(n.AcceptedBy), name(n.UndoneBy)
		cp.NewUsual = &n
	}
	return &cp
}
