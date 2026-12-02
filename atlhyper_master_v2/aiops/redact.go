package aiops

// 「谁做的」（处理人、时间线里的操作人、转交对象与留言）只给能看操作人的人；网关按权限决定是否裁剪

// WithoutOperators 去掉操作人的副本：处理人只留认领时间（界面写「有人在处理」）。不改原对象（可能来自共享缓存）
func (inc *Incident) WithoutOperators() *Incident {
	cp := *inc
	if inc.Owner != nil {
		cp.Owner = &IncidentOwner{ClaimedAt: inc.Owner.ClaimedAt}
	}
	return &cp
}

// WithoutOperators 详情去掉操作人的副本：处理人同上；认领 / 转交 / 放手的时间线原文与展示里的人名、留言清空
func (d *IncidentDetail) WithoutOperators() *IncidentDetail {
	cp := *d
	cp.Incident = *d.Incident.WithoutOperators()
	if d.Timeline != nil {
		cp.Timeline = make([]*IncidentTimeline, len(d.Timeline))
		for i, t := range d.Timeline {
			if t == nil {
				continue
			}
			tc := *t
			switch t.EventType {
			case TimelineClaimed, TimelineHandedOff, TimelineReleased:
				tc.Detail = ""
			}
			cp.Timeline[i] = &tc
		}
	}
	if d.TimelineView != nil {
		cp.TimelineView = make([]IncidentTimelineItem, len(d.TimelineView))
		for i, it := range d.TimelineView {
			it.Actor, it.Target, it.Note = "", "", ""
			cp.TimelineView[i] = it
		}
	}
	return &cp
}
