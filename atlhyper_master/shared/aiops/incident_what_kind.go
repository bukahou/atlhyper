package aiops

// 说不出更具体的时，按单位、按信号归到哪一种「出了什么事」

func kindOfUnit(unit UsualUnit, now *float64) string {
	switch unit {
	case UsualPercent:
		return WhatFailing
	case UsualPerMinute:
		if now != nil && *now == 0 {
			return WhatNoRequests
		}
		return WhatFewRequests
	case UsualPerSecond:
		return WhatRequestsOff
	case UsualPer5Min:
		return WhatErrorLogs
	}
	return WhatSlow
}

func kindOfSignal(p *IncidentProblem, knowsReplicas bool) string {
	switch {
	case p.Signal == SignalContainerCrash && p.Reason != "":
		return WhatContainer
	case p.Signal == SignalRestarts:
		return WhatRestarted
	case p.Signal == SignalK8sEvent && p.Reason != "":
		return WhatEvent
	case p.Signal == SignalNodeDown && p.Reason != "":
		return WhatNode
	case p.Signal == SignalWorkloadUnavailable && knowsReplicas:
		return WhatUnavailable
	}
	return WhatSignal
}
