// action_plan_codes.go 方案各步的原因码，与方案接口的出错。

package model

import "errors"

// 方案步骤的说明代码（PlanStep.Code；通知按它写结果的句子）
const (
	PlanCodeCriteriaMet    = "criteria_met"
	PlanCodeCriteriaNotMet = "criteria_not_met"
	PlanCodeCommandFailed  = "command_failed"
	PlanCodeResumed        = "resumed" // Master 重启后接着观察
	// PlanCodeNotDelivered 指令到时限没被 Agent 取走、已撤回：什么都没改
	PlanCodeNotDelivered = "not_delivered"
	// PlanCodeWithdrawn 有人点了撤回（撤回的人在这一步的操作人里）
	PlanCodeWithdrawn = "withdrawn"
	// PlanCodeIncidentRecovered 批准之后事件恢复或关闭了，指令还没被取走：撤掉
	PlanCodeIncidentRecovered = "incident_recovered"
	// PlanCodeAutoDisabled 自己执行的方案，指令还没被取走时自动执行被关掉、或白名单不再包括它：撤掉
	PlanCodeAutoDisabled = "auto_disabled"
	// PlanCodePreviousUnverified 自己执行的方案，指令还没被取走时同一对象上一次的执行结果变成了待核实：撤掉
	PlanCodePreviousUnverified = "previous_unverified"
	// PlanCodeRecoveredAfterTaken 批准之后、拿到执行结果（或等到上限）之前事件已经恢复，但指令当时已被取走：照做（标记步，状态不变）
	PlanCodeRecoveredAfterTaken = "recovered_after_taken"
	// PlanCodeNotIssued 指令没能下发（指令历史写不进、入队失败、集群不在线等）：什么都没改
	PlanCodeNotIssued = "not_issued"
	// PlanCodeResultUnknown 指令已被取走、结果没回来：照常观察
	PlanCodeResultUnknown = "result_unknown"
	// PlanCodeChangedElsewhere 观察期内方案改的字段又被别处写过（哪怕写回了同样的值）：不自动改回，要人看
	PlanCodeChangedElsewhere = "changed_elsewhere"
	// PlanCodeNoData 观察期满后一直没有能拿来判的新数据（快照读不到或太旧、要看的那类这一轮没采到、服务指标查不到）：没法判，不改回
	PlanCodeNoData = "no_data"
	// PlanCodeTargetMissing 对象不在了
	PlanCodeTargetMissing = "target_missing"
	// PlanCodeContainerGone 对象还在、要改的容器不在了（改名或删掉）：对象变了，说不上这次改动有没有效，不改回，记失败等人看
	PlanCodeContainerGone = "container_gone"
	// PlanCodeIncidentClosed 方案挂的事件已关闭，还没批准的方案作废
	PlanCodeIncidentClosed = "incident_closed"
	// PlanCodeNotApprovedInTime 不挂在事件上的方案到期没人批准，作废
	PlanCodeNotApprovedInTime = "not_approved_in_time"
	// PlanCodeSuperseded 同一事件有了新的调查结论：更早报告里还待批准的方案作废
	PlanCodeSuperseded = "superseded"
	// PlanCodeRolloutDone 滚动完成（状态仍是观察中）；有服务指标条件时从这一刻起盯
	PlanCodeRolloutDone = "rollout_done"
	// PlanCodeAwaitingController K8s 的控制器还没处理到这次改动（对象的 generation 比 observedGeneration 新，状态仍是观察中）：
	// 副本与就绪数还是改动之前的，先不判
	PlanCodeAwaitingController = "awaiting_controller"
	// PlanCodeControllerCaughtUp 控制器处理到了（状态仍是观察中）：从这一刻起重新盯满观察期
	PlanCodeControllerCaughtUp = "controller_caught_up"
	// PlanCodeControllerBehind 到观察期结束（含顺延）控制器仍没处理到这次改动：说不上有没有效，不改回
	PlanCodeControllerBehind = "controller_behind"
	// PlanCodeResultUnverified 没达标，但改动的指令没有执行回执（或两份回执相反）：不知道是没执行还是执行了没用，没有自动改回，待核实
	PlanCodeResultUnverified = "result_unverified"
	// PlanCodeTooFewRequests 判定窗口里请求太少，没法判延迟 / 错误率：不改回
	PlanCodeTooFewRequests = "too_few_requests"
	// PlanCodePodsRebuilt 滚动完成之后对象的 Pod 又被删掉重建过：读容器结束记录的条件（重启、内存超限）看不全，期满顺延后仍看不全，不改回
	PlanCodePodsRebuilt = "pods_rebuilt"
	// PlanCodeRestartUnconfirmed 重启的观察期满、服务指标达标，但重启有没有执行没法确认（没有执行回执，也没看到下发之后新起的 Pod）：
	// 不把效果记在这次重启上，状态记失败
	PlanCodeRestartUnconfirmed = "restart_unconfirmed"
	// PlanCodeResumeUnverified 主控重启后接手（执行或改回去）：上一条指令有没有执行查不清（指令历史查不到或结果不明，宽限期内也没等到；
	// 改版前进的改回去中没记指令号），对象也还不是那条指令要设的值：没有重发，记失败等人看
	PlanCodeResumeUnverified = "resume_unverified"
	// PlanCodeLeftTooLong 观察、改回去、执行到一半之后很久没人看着（主控停了很久，或还原了那时候的备份）：不自动改回、不重新下发，停下等人看
	PlanCodeLeftTooLong = "left_too_long"
	// PlanCodeResumeManaged 主控重启后接手：对象已归 HPA 或开了自动同步 / 自动纠偏的 Argo CD 管，重发会被改回：没有重发，记失败等人看
	PlanCodeResumeManaged = "resume_managed"
	// PlanCodeRollbackManaged 观察期满没达标、要改回去时，对象已归 HPA 或开了自动同步 / 自动纠偏的 Argo CD 管，改回去会被改走：没有改回，记失败等人看
	PlanCodeRollbackManaged = "rollback_managed"
	// PlanCodeIncidentReopened 没达标，但方案挂的事件已关闭、同一个对象又另开了一起：改回会动到新事件正在看的对象，没有自动改回，记失败等人看
	PlanCodeIncidentReopened = "incident_reopened"
	// PlanCodeTargetReplaced 方案改的对象已被删掉、又建了同名的（UID 不同；旧版 Agent 不带 UID 时按创建时间认）：
	// 现在的不是方案当初看的那一个，不下发、不改回，记失败等人看
	PlanCodeTargetReplaced = "target_replaced"
	// PlanCodeTargetChanged Agent 写之前核对出对象的设定在下发之后被改过（generation 不是下发时快照里的）：没有执行，
	// 记失败等人看（改回去时同样不改回）
	PlanCodeTargetChanged = "target_changed"
	// PlanCodeProfileCaptured 抓剖析：抓到了
	PlanCodeProfileCaptured = "profile_captured"
	// PlanCodeProfileUnreached 抓剖析：连不上剖析端口或超时
	PlanCodeProfileUnreached = "profile_unreached"
	// PlanCodeNoProfileTarget 抓剖析：这个服务已经没有能抓的 Pod
	PlanCodeNoProfileTarget = "no_profile_target"
)

var (
	// ErrPlanNotFound 没有这个方案
	ErrPlanNotFound = errors.New("没有这个方案")
	// ErrPlanState 方案当前的状态不允许这个动作（如已经批准过）
	ErrPlanState = errors.New("方案当前的状态不允许这样做")
	// ErrPlanTargetBusy 同一个对象上已经有一个方案在执行或观察
	ErrPlanTargetBusy = errors.New("这个对象上已经有一个方案在执行或观察，等它结束再动")
	// ErrPlanInvalid 改动不合格（对象类型、名字、参数）
	ErrPlanInvalid = errors.New("改动不合格")
	// ErrPlanExpired 方案已作废：挂的事件已关闭，或不挂事件的方案过了批准期限
	ErrPlanExpired = errors.New("方案已作废：事件已经关闭，或过了批准期限")
	// ErrPlanIncidentRecovered 核对过之后、写入批准的那一刻，方案挂的事件刚进了恢复观察：没有执行，方案留在待批准
	ErrPlanIncidentRecovered = errors.New("事件刚恢复，没有执行；方案还在，要执行请看一眼现在的情况再批准一次")
	// ErrPlanIncidentChanged 同上，事件刚又复发（或状态变成了别的样子）：没有执行，方案留在待批准
	ErrPlanIncidentChanged = errors.New("事件的状态刚变过（又出问题了），没有执行；方案还在，请看一眼现在的情况再批准一次")
	// ErrPlanCommandTaken 要撤回时指令已被 Agent 取走：撤不掉，照常执行与观察
	ErrPlanCommandTaken = errors.New("指令已经被 Station 取走，撤不掉了；会照常执行并观察")
	// ErrPlanArgoManaged 对象归 Argo CD 管且开了自动同步或自动纠偏，这个改动会改清单：执行了也会被改回去，要去 git 里改
	ErrPlanArgoManaged = errors.New("对象归 Argo CD 管且开了自动同步或自动纠偏，改动会被改回去，请在 git 里改")
	// ErrPlanHPAManaged 调副本数而对象归 HPA 管：调的数会被 HPA 按指标改回，要改去调 HPA 的最少 / 最多副本数
	ErrPlanHPAManaged = errors.New("对象归 HPA 管，调的副本数会被 HPA 改回，请去改 HPA 的最少 / 最多副本数")
	// ErrPlanOwnWorkload 要换镜像、改副本数的是 AtlHyper 自己的工作负载：不建方案、不执行，去部署清单里改
	ErrPlanOwnWorkload = errors.New("是 AtlHyper 自己的工作负载，镜像与副本数去部署清单里改，没有执行")
	// ErrPlanTargetMissing 批准时集群最新快照里找不到改动的对象或容器：不执行，方案留在待批准
	ErrPlanTargetMissing = errors.New("集群最新快照里找不到改动的对象或容器，没有执行")
	// ErrPlanTargetReplaced 批准时改的对象已被删掉、又建了同名的（不是方案当初看的那一个）：不执行，方案留在待批准
	ErrPlanTargetReplaced = errors.New("改的对象已被删掉重建，现在的不是方案当初看的那一个，没有执行")
	// ErrPlanResultPending 批准后指令没能下发（集群没有改动），记成失败时写不进库：方案暂时还是执行中，库恢复后补记成没下发
	ErrPlanResultPending = errors.New("指令没能下发，集群没有改动；记成失败时暂时写不进库，恢复后补记")
)
