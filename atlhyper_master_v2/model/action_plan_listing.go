package model

// PlanListing 一起事件（或一个集群）的方案：没结束的全都在，已结束的只列最近的几份，没列的有几份写在 FinishedOmitted
type PlanListing struct {
	// Plans 没结束的在前，其后是已结束的；各自新的在前
	Plans []*ActionPlan
	// FinishedOmitted 更早结束、没有列出来的几份
	FinishedOmitted int
	// Leftover 同一对象上一起事件留下的：没达标，但那起事件已结束、又另开了这一起，所以没有自动改回，改动还在（ChangeGone 为真的后来又被别处改过）
	Leftover []*ActionPlan
}

// Empty 一份也没有（列出来的、没列的、上一起留下的）
func (l *PlanListing) Empty() bool {
	return l == nil || (len(l.Plans) == 0 && l.FinishedOmitted == 0 && len(l.Leftover) == 0)
}
