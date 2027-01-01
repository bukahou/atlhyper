package source

import (
	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// noteToldOnce 发布卡住、旧版本还在接请求：等发布的人处理，告诉过一次就够，不隔几个小时催一次
func noteToldOnce(details map[string]string, p *aiops.IncidentProblem) {
	if p.Rollout == nil {
		return
	}
	details[alert.DetailOnce] = ""
	if p.Rollout.OldServing {
		details[alert.DetailOnce] = p.Signal
	}
}
