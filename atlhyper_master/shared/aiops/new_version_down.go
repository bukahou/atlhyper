package aiops

// saysSignal 说的是哪一类信号（不是坏掉的数、内存、发布卡住这些另有说法的）
func (w *IncidentWhat) saysSignal() bool {
	return w.Number == nil && w.Memory == nil && w.Kind != WhatRollout && w.Kind != WhatNoPods
}

// OnlyNewVersionDown 坏的只是没起来的新版本、旧的都在接请求，而这个问题说的正是容器、副本坏了：通知与页面都写成「新版本起不来」
func (r *WorkloadReplicas) OnlyNewVersionDown(p *IncidentProblem) bool {
	return r != nil && r.NewVersionDown && p != nil && looksBroken(p.Signal)
}
