package investigation

import "AtlHyper/atlhyper_master/shared/model"

// planCodeTexts 方案步骤说明代码的意思
var planCodeTexts = map[string]string{
	model.PlanCodeCriteriaMet:       "达标",
	model.PlanCodeCriteriaNotMet:    "没达标",
	model.PlanCodeCommandFailed:     "指令执行失败",
	model.PlanCodeNotDelivered:      "指令没被 Station 取走，什么都没改",
	model.PlanCodeWithdrawn:         "有人撤回，指令还没被 Station 取走，什么都没改",
	model.PlanCodeIncidentRecovered: "批准后事件已恢复或关闭，指令还没被 Station 取走，撤掉了，什么都没改",
	model.PlanCodeAutoDisabled:      "自动执行已关掉或不再允许这种改动，指令还没被 Station 取走，撤掉了，什么都没改",

	model.PlanCodeLateSuccess:         "下结论之后才收到执行回执：Station 回报执行成功（结论不变）",
	model.PlanCodeLateFailure:         "下结论之后才收到执行回执：Station 回报执行失败，这次改动没有执行（结论不变）",
	model.PlanCodeLateRollbackSuccess: "下结论之后才收到改回去的执行回执：Station 回报执行成功（结论不变）",
	model.PlanCodeLateRollbackFailure: "下结论之后才收到改回去的执行回执：Station 回报执行失败，没有改回去（结论不变）",
	model.PlanCodeConflictingReceipts: "同一条指令先后回报了相反的结果，两条都留着，以先收到的为准",
	model.PlanCodeRecoveredAfterTaken: "批准后事件已恢复，指令当时已经被 Station 取走，照常执行；事件恢复不一定是这次改动的作用",

	model.PlanCodeNotIssued:          "指令没能下发，什么都没改",
	model.PlanCodeResultUnknown:      "指令的结果没回来，照常观察",
	model.PlanCodeResumed:            "Master 重启后接着观察",
	model.PlanCodeChangedElsewhere:   "对象被别处改过，没有自动改回或重发",
	model.PlanCodeResumeUnverified:   "Master 重启后接手时查不清上一条下发的指令（执行或改回去）有没有执行，对象还不是那条指令要设的值，没有重发",
	model.PlanCodeLeftTooLong:        "主控很久没有在看（停了很久才起来，或还原了那时候的备份），这段时间发生过什么不知道，没有自动改回，也没有重新下发",
	model.PlanCodeResumeManaged:      "Master 重启后接手时对象已归 HPA 或自动纠偏的 Argo CD 管，没有重发",
	model.PlanCodeRollbackManaged:    "没达标，但要改回去时对象已归 HPA 或自动同步 / 自动纠偏的 Argo CD 管，改回去会被改走，没有改回",
	model.PlanCodeIncidentReopened:   "没达标，但原来的事件已结束、同一个对象又另开了一起，改回会动到新事件正在看的对象，没有自动改回",
	model.PlanCodeNoData:             "观察期满后读不到数据，没法判断",
	model.PlanCodeTargetMissing:      "对象不在了",
	model.PlanCodeContainerGone:      "要改的容器已不在（改名或删掉了），对象变了，没法判断这次改动有没有效，没有改回",
	model.PlanCodeTargetReplaced:     "对象已被删掉、又建了同名的，现在的不是方案改的那一个，没有下发或改回",
	model.PlanCodeTargetChanged:      "Station 写之前核对出对象的设定在下发之后被改过，没有执行或改回",
	model.PlanCodeIncidentClosed:     "事件已关闭，没批准的方案作废",
	model.PlanCodeNotApprovedInTime:  "到期没人批准，作废",
	model.PlanCodeSuperseded:         "有了新的调查结论，这份作废",
	model.PlanCodeRolloutDone:        "滚动完成（从滚动完成起盯的从这时起算）",
	model.PlanCodeAwaitingController: "K8s 还没处理到这次改动，副本数还是改动之前的，先等",
	model.PlanCodeControllerCaughtUp: "K8s 处理到了这次改动，从这时起重新盯",
	model.PlanCodeControllerBehind:   "到观察期结束 K8s 仍没处理到这次改动，说不上有没有效，没有改回",
	model.PlanCodeResultUnverified:   "没达标，但改动的指令没有执行回执（或两份回执相反），不知道是没执行还是执行了没用，没有自动改回，等人核实",
	model.PlanCodePreviousUnverified: "同一对象上一次的执行结果变成了待核实，指令还没被取走，AtlHyper 自己撤回了，什么都没改",
	model.PlanCodeVerifiedEffective:  "有人去集群里核实过：实际生效了",
	model.PlanCodeVerifiedNoEffect:   "有人去集群里核实过：实际没生效",
	model.PlanCodeTooFewRequests:     "判定窗口里请求太少，没法判断，没有改回",
	model.PlanCodeRestartUnconfirmed: "服务指标达标，但重启有没有执行没法确认（没有执行回执，也没看到下发之后新起的 Pod），达标不算这次重启的效果",
	model.PlanCodePodsRebuilt:        "滚动完成之后 Pod 又被删掉重建过，重启 / 内存超限看不全，没法判断，没有改回",
	model.PlanCodeProfileCaptured:    "抓到了剖析",
	model.PlanCodeProfileUnreached:   "连不上剖析端口或超时",
	model.PlanCodeNoProfileTarget:    "这个服务已经没有能抓的 Pod",
}

// planVerifyTexts 待核实的原因
var planVerifyTexts = map[string]string{
	model.PlanVerifyContradicted:    "后来到的执行回执与结论相反",
	model.PlanVerifyConflicting:     "同一条指令先后回报了相反的结果",
	model.PlanVerifyResultUnknown:   "改动的指令没有执行回执，不知道执行没执行",
	model.PlanVerifyRollbackUnknown: "改回去的指令没有执行回执，不知道改回没改回",
	model.PlanVerifyLeftTooLong:     "观察期里主控没有在看，过了很久才接上，不知道后来怎么样了",
}

func planCodeText(code string) string {
	if t, ok := planCodeTexts[code]; ok {
		return t
	}
	return "原因未登记"
}
