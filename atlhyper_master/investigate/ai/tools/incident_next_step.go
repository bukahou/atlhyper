package tools

import (
	"time"

	"AtlHyper/atlhyper_master/investigate/nextstep"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// nextStepFieldText get_incident 里 nextStep 的说明（与调查上下文的那一节同一份话）
const nextStepFieldText = "没关闭的事件带 nextStep：现在在哪一步、怎样算恢复、多久自动关闭，是平台自己的规则，问「为什么还开着」「会不会自己好」按它答；"

// incidentRowWithNextStep 事件的一行，加上平台接下来怎么处理它
func incidentRowWithNextStep(detail *aiops.IncidentDetail) map[string]any {
	out := incidentRow(&detail.Incident)
	if text := nextstep.Describe(&detail.Incident, detail.Observation, time.UTC); text != "" {
		out["nextStep"] = text
	}
	return out
}
