// atlhyper_master_v2/model/action_plan.go
// 方案（A1）：一个具体改动 → 批准 → 执行 → 观察 → 达标或改回去
package model

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"errors"
	"fmt"
	"slices"
	"time"

	"AtlHyper/model_v3/command"
)

// 方案的状态
const (
	PlanProposed       = "proposed"
	PlanExecuting      = "executing"
	PlanWatching       = "watching"
	PlanSucceeded      = "succeeded"
	PlanFailed         = "failed"
	PlanRollingBack    = "rolling_back"
	PlanRolledBack     = "rolled_back"
	PlanRollbackFailed = "rollback_failed"
	PlanKept           = "kept"
	PlanExpired        = "expired"
	// PlanWithdrawn 批准之后、指令被 Agent 取走之前撤掉的：集群没有改动。结束状态，要再执行得另建方案
	PlanWithdrawn = "withdrawn"
)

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

// PlanWatchMarker 观察里的标记步：状态不变，只记下从哪一刻起盯、在等什么、或执行时事件已经恢复，不是一次新的执行
func PlanWatchMarker(code string) bool {
	switch code {
	case PlanCodeRolloutDone, PlanCodeAwaitingController, PlanCodeControllerCaughtUp, PlanCodeRecoveredAfterTaken, PlanCodeConflictingReceipts:
		return true
	}
	return false
}

// PlanActorSystem AtlHyper 自己做的那几步（下发、观察、改回去，以及 3 档按白名单自己执行的批准）在步骤里记的操作人
const PlanActorSystem = "atlhyper"

// PlanActor 批准方案的人：UserID 记进指令历史（0 = atlhyper 自己），Name 记进方案的步骤
type PlanActor struct {
	UserID int64
	Name   string
}

// 方案的来源
const (
	PlanSourceInvestigation = "investigation" // 调查报告里的建议（标题与理由是 AI 写的）
	PlanSourceCapacity      = "capacity"      // 容量页「生成方案」（标题与理由由规则生成）
	PlanSourceManual        = "manual"        // 手动建（POST /plans）
	// PlanSourceProfileSuggestion 服务慢而 CPU 不高时 AtlHyper 建议抓一次协程剖析（规则建，理由在 reason）
	PlanSourceProfileSuggestion = "profile_suggestion"
)

// PlanCreateRequest POST /api/v2/plans 的请求体
type PlanCreateRequest struct {
	ClusterID string     `json:"clusterId"`
	Change    PlanChange `json:"change"`
}

// PlanInFlight 处在「批准之后、结束之前」的状态：同一个对象同时只能有一个
var PlanInFlight = []string{PlanExecuting, PlanWatching, PlanRollingBack}

// PlanOpenStatuses 还没结束的状态：待批准，或已批准还在执行、观察、改回去
var PlanOpenStatuses = append([]string{PlanProposed}, PlanInFlight...)

// PlanIsOpen 这个状态是不是还没结束
func PlanIsOpen(status string) bool {
	for _, s := range PlanOpenStatuses {
		if s == status {
			return true
		}
	}
	return false
}

// 改动的类型
const (
	ChangeScale        = "scale"
	ChangeUpdateImage  = "update_image"
	ChangeRestart      = "restart"
	ChangeSetResources = "set_resources"
	// ChangeRollbackImage 回到上一次的镜像：镜像不由请求给，建方案时从对象的版本历史里找（只有 Deployment 有，名下的 ReplicaSet）
	ChangeRollbackImage = "rollback_image"
	// ChangeCaptureProfile 抓一次剖析（只读，不改对象）：连这个服务一个 Pod 的剖析端口抓一次，结果挂回方案。
	// Target 是服务所属的工作负载（审计、页面显示用）；只由规则建，调查与手动建方案都不能提
	ChangeCaptureProfile = "capture_profile"
)

// PlanChangeKinds 所有改动类型（规格的枚举与它一致）
var PlanChangeKinds = []string{ChangeScale, ChangeUpdateImage, ChangeRestart, ChangeSetResources, ChangeRollbackImage, ChangeCaptureProfile}

// ReportChangeKinds 调查（交报告工具）能提的改动类型（工具的枚举与它一致）：抓剖析只由规则提
var ReportChangeKinds = []string{ChangeScale, ChangeUpdateImage, ChangeRestart, ChangeSetResources, ChangeRollbackImage}

// planChangeLabels 改动类型的叫法（给模型读的上下文与工具结果用）；与前端 plan-change-kinds.ts 一字不差，由 changes 的测试核对
var planChangeLabels = map[string]string{
	ChangeScale:          "调副本数",
	ChangeUpdateImage:    "换镜像",
	ChangeRestart:        "滚动重启",
	ChangeSetResources:   "改 CPU / 内存",
	ChangeRollbackImage:  "回到上一次的镜像",
	ChangeCaptureProfile: "抓协程剖析",
}

// PlanChangeLabel 改动类型的叫法；没登记的写「改动」
func PlanChangeLabel(kind string) string {
	if l, ok := planChangeLabels[kind]; ok {
		return l
	}
	return "改动"
}

// PlanTargetKinds 能改的对象类型（与 Agent 的写动作同一份；DaemonSet 不能 scale，见 command.CheckTargetKind）
var PlanTargetKinds = command.WorkloadKinds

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
	ErrPlanCommandTaken = errors.New("指令已经被 Agent 取走，撤不掉了；会照常执行并观察")
	// ErrPlanArgoManaged 对象归 Argo CD 管且开了自动同步或自动纠偏，这个改动会改清单：执行了也会被改回去，要去 git 里改
	ErrPlanArgoManaged = errors.New("对象归 Argo CD 管且开了自动同步或自动纠偏，改动会被改回去，请在 git 里改")
	// ErrPlanHPAManaged 调副本数而对象归 HPA 管：调的数会被 HPA 按指标改回，要改去调 HPA 的最少 / 最多副本数
	ErrPlanHPAManaged = errors.New("对象归 HPA 管，调的副本数会被 HPA 改回，请去改 HPA 的最少 / 最多副本数")
	// ErrPlanTargetMissing 批准时集群最新快照里找不到改动的对象或容器：不执行，方案留在待批准
	ErrPlanTargetMissing = errors.New("集群最新快照里找不到改动的对象或容器，没有执行")
	// ErrPlanTargetReplaced 批准时改的对象已被删掉、又建了同名的（不是方案当初看的那一个）：不执行，方案留在待批准
	ErrPlanTargetReplaced = errors.New("改的对象已被删掉重建，现在的不是方案当初看的那一个，没有执行")
	// ErrPlanResultPending 批准后指令没能下发（集群没有改动），记成失败时写不进库：方案暂时还是执行中，库恢复后补记成没下发
	ErrPlanResultPending = errors.New("指令没能下发，集群没有改动；记成失败时暂时写不进库，恢复后补记")
)

// PlanTarget 改哪个对象
type PlanTarget struct {
	Kind      string `json:"kind" jsonschema:"对象类型：Deployment / StatefulSet / DaemonSet（DaemonSet 不能 scale）"`
	Namespace string `json:"namespace" jsonschema:"命名空间"`
	Name      string `json:"name" jsonschema:"名字"`
}

// PlanChange 一个改动（按 kind 用不同的字段；缺字段即拒绝，⛔ 不按零值去执行）
type PlanChange struct {
	Kind      string            `json:"kind" jsonschema:"scale = 改副本数；update_image = 换镜像；restart = 滚动重启；set_resources = 改容器的 requests / limits；rollback_image = 回到上一次的镜像（只对 Deployment，不给 image，由版本历史定）"`
	Target    PlanTarget        `json:"target"`
	Container string            `json:"container,omitempty" jsonschema:"update_image / set_resources / rollback_image 必填：容器名"`
	Replicas  *int32            `json:"replicas,omitempty" jsonschema:"scale 必填：改成几个副本"`
	Image     string            `json:"image,omitempty" jsonschema:"update_image 必填：新镜像"`
	Requests  map[string]string `json:"requests,omitempty" jsonschema:"set_resources：改成的 requests（只写要改的项，键是 cpu / memory，值是 K8s 数量写法如 512Mi）"`
	Limits    map[string]string `json:"limits,omitempty" jsonschema:"set_resources：改成的 limits（只写要改的项，cpu / memory）"`
	// 以下几项只有 capture_profile 用（CaptureProfileFields，交报告工具不提供，见 enricher）：服务的链路名、抓哪个 Pod（空 = 批准时再选）、
	// 剖析种类与秒数、服务的命名空间与环境。capture_profile 的 Target 是服务背后的 K8s 工作负载（命名空间是 K8s 落点）；
	// 不带 serviceNamespace 的是加这一项之前建的方案，那时 Target.Namespace 记的是服务的命名空间（ProfileService 照此读）
	Service     string `json:"service,omitempty"`
	Pod         string `json:"pod,omitempty"`
	ProfileKind string `json:"profileKind,omitempty"`
	Seconds     int    `json:"seconds,omitempty"`
	// ServiceNamespace 服务的命名空间（链路里的，可能与 K8s 落点不同；空串 = 服务没报命名空间）
	ServiceNamespace *string `json:"serviceNamespace,omitempty"`
	// Environment 服务的环境（空串 = 没报环境）；不带 = 不分环境（以前建的方案都是这样）
	Environment *string `json:"environment,omitempty"`
}

// CaptureProfileFields 只有 capture_profile 用的几项（JSON 名）：别的改动不许带，交报告工具不给模型
var CaptureProfileFields = []string{"service", "pod", "profileKind", "seconds", "serviceNamespace", "environment"}

// ProfileService capture_profile 抓的是哪个服务：服务的命名空间与环境（nil = 不分环境）。
// 加 serviceNamespace 之前建的方案按 Target.Namespace（那时记的就是服务的命名空间）
func (c PlanChange) ProfileService() (namespace string, env *string) {
	if c.ServiceNamespace != nil {
		return *c.ServiceNamespace, c.Environment
	}
	return c.Target.Namespace, c.Environment
}

// Validate 按 kind 校验，返回第一处问题（各处见 Problems）；参数校验与 Agent 执行前用的是同一套（model_v3/command）
func (c PlanChange) Validate() error {
	if problems := c.Problems(); len(problems) > 0 {
		return problems[0].Err
	}
	return nil
}

// Command 这个改动对应的指令动作与参数
func (c PlanChange) Command() (action string, params command.QueryParams, err error) {
	switch c.Kind {
	case ChangeScale:
		return command.ActionScale, command.ScaleParams{Replicas: c.Replicas}, nil
	case ChangeUpdateImage:
		return command.ActionUpdateImage, command.UpdateImageParams{Container: c.Container, Image: c.Image}, nil
	case ChangeRestart:
		return command.ActionRestart, nil, nil
	case ChangeSetResources:
		return command.ActionSetResources, command.SetResourcesParams{Container: c.Container, Requests: c.Requests, Limits: c.Limits}, nil
	case ChangeRollbackImage:
		return command.ActionUpdateImage, command.UpdateImageParams{Container: c.Container, Image: c.Image}, nil
	case ChangeCaptureProfile:
		return command.ActionCaptureProfile, command.CaptureProfileParams{Kind: c.ProfileKind, Seconds: c.Seconds}, nil
	}
	return "", nil, fmt.Errorf("未知的改动类型 %q", c.Kind)
}

// RollbackKinds 有版本历史、能「回到上一次的镜像」的对象类型
var RollbackKinds = []string{"Deployment"}

// ChangeTargetKinds 这种改动能对哪些对象类型做（方案校验、白名单校验、设置页的可选项都按它）
func ChangeTargetKinds(change string) []string {
	if change == ChangeCaptureProfile {
		return slices.Clone(PlanTargetKinds) // 抓的是名下的 Pod，对象只用来写明是谁
	}
	action, _, err := PlanChange{Kind: change}.Command()
	if err != nil {
		return nil
	}
	kinds := []string{}
	for _, k := range PlanTargetKinds {
		if command.CheckTargetKind(action, k) != nil || (change == ChangeRollbackImage && !slices.Contains(RollbackKinds, k)) {
			continue
		}
		kinds = append(kinds, k)
	}
	return kinds
}

// 改不回去的原因（ActionPlan.IrreversibleReason）
const (
	PlanIrreversibleRestart       = "restart"        // 重启做了就做了，只能观察
	PlanIrreversibleUnset         = "unset_before"   // 改的项里有原来没设值的，改回去没法把它删掉
	PlanIrreversibleTargetMissing = "target_missing" // 对象或容器不在快照里（这一类这一轮采到了）：批准时同一核对会拦下
	// PlanIrreversibleTargetUnverified 对象或容器不在快照的列表里，而这一类这一轮没采到或还没有快照：
	// 批准时核对不了，照样执行，记不下原值
	PlanIrreversibleTargetUnverified = "target_unverified"
	PlanIrreversibleReadOnly         = "read_only" // 只读（抓剖析），不改任何东西，用不着改回
)

// Reversible 这种改动能不能改回去（重启做了就做了，只能观察；抓剖析只读）；具体到某个对象还要看原值，见 actions
func (c PlanChange) Reversible() bool {
	return c.Kind != ChangeRestart && c.Kind != ChangeCaptureProfile
}

// IsReadOnly 只读的改动（抓剖析）：不查 Argo、不记原值、不观察
func (c PlanChange) IsReadOnly() bool { return c.Kind == ChangeCaptureProfile }

// ChangesTarget 做成了就动过对象的改动：认得的种类里去掉只读的；认不出种类的不算
func (c PlanChange) ChangesTarget() bool {
	return slices.Contains(PlanChangeKinds, c.Kind) && !c.IsReadOnly()
}

// EntityKey 改动对象的实体键（与 AIOps 同一写法：namespace/类型小写/名字）。
// 抓剖析用服务的实体键：它不改对象，不该与改同一工作负载的方案互斥（同一对象同时只能一个方案在执行 / 观察）
func (c PlanChange) EntityKey() string {
	if c.Kind == ChangeCaptureProfile {
		// 服务实体键（与事件里这个服务同一个键；带环境时环境进名字段）。以前建的方案（没有服务命名空间与环境）与以前逐字相同
		ns, env := c.ProfileService()
		e := ""
		if env != nil {
			e = *env
		}
		return aiops.ServiceKey(ns, c.Service, e)
	}
	return c.Target.Namespace + "/" + lowerKind(c.Target.Kind) + "/" + c.Target.Name
}

func lowerKind(k string) string {
	b := []byte(k)
	for i, ch := range b {
		if ch >= 'A' && ch <= 'Z' {
			b[i] = ch + 'a' - 'A'
		}
	}
	return string(b)
}

// 成功条件的指标
const (
	CriterionAvailable = "workload.available" // 可用副本数 / 期望副本数（1 = 全部可用）
	CriterionRestarts  = "workload.restarts"  // 观察期内这个工作负载的 Pod 新增的重启次数
	CriterionOOMKills  = "workload.oom_kills" // 观察期内因内存超限被终止的次数
	// CriterionServiceP99 服务的 P99 延迟（毫秒），按判定窗口（滚动完成到期满）经 Agent 现查
	CriterionServiceP99 = "service.p99_ms"
	// CriterionServiceErrorRate 服务的错误率（0–1），同上
	CriterionServiceErrorRate = "service.error_rate"
)

// IsServiceCriterion 这个指标是不是服务指标（期满时按判定窗口现查；有它时从滚动完成起盯）
func IsServiceCriterion(metric string) bool {
	return metric == CriterionServiceP99 || metric == CriterionServiceErrorRate
}

// 条件是怎么来的
const (
	CriterionSourceDefault  = "default"  // 每个方案都有的两条（副本全部可用、没有容器被终止）
	CriterionSourceIncident = "incident" // 按方案挂的事件里出过的信号加的
	CriterionSourceChange   = "change"   // 不挂事件的方案按改动加的（改内存 → 不再因内存超限被终止）
)

// PlanCriterion 一个成功条件：观察期结束时 metric op value 成立（只增不减的指标观察期内随时可判没达标）
type PlanCriterion struct {
	Metric    string  `json:"metric"`
	EntityKey string  `json:"entityKey"`
	Op        string  `json:"op"` // eq / lte / gte
	Value     float64 `json:"value"`
	// Source 条件是怎么来的（CriterionSource*）
	Source string `json:"source"`
	// Service 服务指标对的链路服务名（EntityKey 是它的服务实体键）；其余为空串
	Service string `json:"service"`
	// Baseline 服务指标的平时值（AIOps 基线 EMA，Value 是平时上沿）；其余为 0
	Baseline float64 `json:"baseline"`
	// MinSamples 服务指标的判定窗口里至少要多少个请求，少了记「数据不够」、不改回；其余为 0
	MinSamples int64 `json:"minSamples"`
}

// 观察从什么时候起算
const (
	WatchFromExecuted    = "executed"     // 执行完成
	WatchFromRolloutDone = "rollout_done" // 滚动完成（有服务指标条件时：滚动期间新旧 Pod 混着接请求，那段不算）
)

// 条件的说明（ActionPlan.CriteriaNote）
const (
	// CriteriaNoteBaselineCold 事件里有延迟 / 错误率的信号，但这个服务还没有平时的数（基线冷启动）：这次不判服务指标
	CriteriaNoteBaselineCold = "baseline_cold"
	// CriteriaNoteNoService 事件里有延迟 / 错误率的信号，但认不出这个对象对应哪个服务：这次不判服务指标
	CriteriaNoteNoService = "no_service"
)

// WatchFromOf 按条件推出观察从什么时候起算：有服务指标条件时从滚动完成起
func WatchFromOf(criteria []PlanCriterion) string {
	for _, c := range criteria {
		if IsServiceCriterion(c.Metric) {
			return WatchFromRolloutDone
		}
	}
	return WatchFromExecuted
}

// PlanStep 方案的一步（状态变化）
type PlanStep struct {
	At        string `json:"at"`
	Status    string `json:"status"`
	Actor     string `json:"actor"` // 用户名 / atlhyper
	CommandID string `json:"commandId"`
	// Code 这一步的说明代码（如 criteria_met / criteria_not_met / command_failed），没有为空串
	Code string `json:"code"`
	// Unmet 下结论的那一步：哪几条成功条件没达标或没法判、当时读到多少（几个服务各判各的，按它写清是哪个）；其余的步与改版前的为空数组
	Unmet []PlanCriterionResult `json:"unmet"`
	// Note 人写的一句话（核实时看到了什么）；其余的步为空串
	Note string `json:"note"`
	// TakenOver 对象被别处接管、因此停下的那一步：是谁、什么时候；其余的步为 null
	TakenOver *PlanTakenOver `json:"takenOver"`
}

// NotIssued 方案的最后一步是「指令没能下发」（失败、代码 PlanCodeNotIssued）：集群没有改动，指令历史里也没有这条指令
func (p *ActionPlan) NotIssued() bool {
	if p == nil || len(p.Steps) == 0 {
		return false
	}
	last := p.Steps[len(p.Steps)-1]
	return last.Status == PlanFailed && last.Code == PlanCodeNotIssued
}

// ActionPlan 一个方案
type ActionPlan struct {
	ID         string     `json:"id"`
	ClusterID  string     `json:"clusterId"`
	IncidentID string     `json:"incidentId"`
	Source     string     `json:"source"` // investigation / manual
	ReportID   int64      `json:"reportId"`
	Title      string     `json:"title"`
	Rationale  string     `json:"rationale"`
	Change     PlanChange `json:"change"`
	// Before 批准时记下的原值（同一形状的改动，用来改回去）；还没批准或不能改回去时为 null
	Before *PlanChange `json:"before"`
	// Impact 批准前看「会发生什么」；只给待批准的方案，对象不在快照里时也为 null
	Impact *PlanImpact `json:"impact"`
	// Argo 对象归 Argo CD 管时：按同步策略是拦下、照常执行并提示会被改回，还是读不到策略；不归 Argo 管或不是待批准时为 null
	Argo *PlanArgo `json:"argo"`
	// HPA 调副本数而对象归 HPA 管时（调的数会被改回：方案不执行，3 档也不自动执行）；不是调副本数、不归 HPA 管或不是待批准时为 null
	HPA          *PlanHPA        `json:"hpa"`
	Criteria     []PlanCriterion `json:"criteria"`
	WatchSeconds int             `json:"watchSeconds"`
	// WatchFrom 观察从什么时候起算（WatchFrom*，由条件推出）
	WatchFrom string `json:"watchFrom"`
	// CriteriaNote 条件的说明（CriteriaNote*）：为什么这次没有服务指标条件；没有说明为空串
	CriteriaNote string `json:"criteriaNote"`
	Reversible   bool   `json:"reversible"`
	// IrreversibleReason 待批准的方案为什么改不回去（PlanIrreversible*）；能改回去或不是待批准时为空串
	IrreversibleReason string `json:"irreversibleReason"`
	Status             string `json:"status"`
	CreatedAt          string `json:"createdAt"`
	UpdatedAt          string `json:"updatedAt"`
	ApprovedBy         string `json:"approvedBy"`
	ApprovedAt         string `json:"approvedAt"`
	// ExpiresAt 待批准、不挂在事件上的方案在这个时刻之前没人批准就作废（挂在事件上的随事件关闭作废）；其余为空串
	ExpiresAt string     `json:"expiresAt"`
	Steps     []PlanStep `json:"steps"`
	// ReasonHidden 看的人没有查看 AI 分析的权限：AI 写的标题与理由已清空
	ReasonHidden bool `json:"reasonHidden"`
	// Reason 规则建的方案为什么建（说法代码 + 参数，页面写成话）；其余为 null
	Reason *Phrase `json:"reason"`
	// Result 抓剖析的方案抓到了什么；其余（与还没抓到的）为 null
	Result *PlanProfileResult `json:"result"`
	// ChangeGone 达标、改动保留（或没达标、因为同一对象另开了一起事件而没有改回）之后，对象现在的值已经不是方案改成的了（常见是被同步回 git 里的值）；快照里看不到对象时为 false
	ChangeGone bool `json:"changeGone"`
	// Gaps 待批准的方案按现在的数据缺哪几项（自动执行要都齐；人批准照常放行）；不是待批准时为空数组
	Gaps []PlanNeedGap `json:"gaps"`
	// ApprovalGaps 批准那一刻缺的几项（空数组 = 都齐）；还没批准、或批准时还没记这一项（改版前）为 null
	ApprovalGaps []PlanNeedGap `json:"approvalGaps"`
	// ConfirmedBy 非重启的改动下结论（达标、没达标要改回）时，改动生效是靠什么确认的：PlanConfirmedBy*；
	// 还没下结论、重启与抓剖析、别处改过、改版前下的结论为空串
	ConfirmedBy string `json:"confirmedBy"`
	// Facts 三件事分开说：指令执行没有、指标达标没有、事件的恢复能不能算它的作用
	Facts PlanFacts `json:"facts"`
	// NeedsVerification 待核实：不知道那条指令到底执行没执行（没有执行回执、回执与结论相反、两份回执相反，PlanVerify*）。
	// 不改原结论、不重新执行，有人核实之前同一个对象不再自动动手；没有为空串，核实过后清空
	NeedsVerification string `json:"needsVerification"`
	// VerifyAbout 待核实的是哪一条指令（PlanVerifyAbout*）；没有待核实为空串
	VerifyAbout string `json:"verifyAbout"`
	// Verifiable 现在能不能点「我核实过了」（待核实、方案已结束）；VerifyNoteMax 那句话最多几个字，不能核实时为 0
	Verifiable    bool `json:"verifiable"`
	VerifyNoteMax int  `json:"verifyNoteMax"`
	// PreviousUnverified 待批准的方案：同一对象上一次（几次）执行结果还没核实的；没有与其余状态为空数组
	PreviousUnverified []PlanUnverified `json:"previousUnverified"`
	// Evidence 调查给的方案：那份报告证实了的判断里，说的就是这条改动的对象的那几条（建方案时对好的；空数组 = 一条都没有，不自动执行）。
	// 不是调查给的、改版前建的、没读到报告、看的人没有查看 AI 分析的权限时为 null
	Evidence []PlanEvidence `json:"evidence"`
	// Withdrawable 现在能不能撤回：执行中、指令还没被 Agent 取走（取走之后撤不掉）
	Withdrawable bool `json:"withdrawable"`
	// AfterRollback 改回去之后再盯一段的结果（PlanAfterRollback*）；没改回过、升级前就已改回的为空串
	AfterRollback string `json:"afterRollback"`
	// TargetUID / TargetCreatedAt 改的是哪一个对象（建方案时按快照记、批准时重记；不对外）：UID 旧版 Agent 不带时为空串，
	// 创建时间读不到为零；改版前的方案都没记
	TargetUID       string    `json:"-"`
	TargetCreatedAt time.Time `json:"-"`
}

// 改动生效靠什么确认的（判断都先比对象现值是不是方案设的值；这里只记有没有执行回执）
const (
	// PlanConfirmedByReceipt Agent 回报执行成功（当场，或之后写进指令历史）
	PlanConfirmedByReceipt = "receipt"
	// PlanConfirmedByCurrentValue 没有执行回执（结果没回来、重启后接手时查不清），只凭对象现值是方案设的值：可能是别处改成了同样的值
	PlanConfirmedByCurrentValue = "current_value"
)

// PlanProfileResult 抓剖析的方案的结果（按剖析的 requested_by = plan:<方案编号> 现查）
type PlanProfileResult struct {
	ProfileID  string `json:"profileId"`
	CapturedAt string `json:"capturedAt"`
	Kind       string `json:"kind"`
	Pod        string `json:"pod"`
	// Namespace / Service / Environment 抓的是哪个服务（剖析记下的服务身份；页面「看剖析」按它去服务详情）；过期时为空，
	// 环境不知道（加环境之前抓的）时不给
	Namespace   string  `json:"namespace"`
	Service     string  `json:"service"`
	Environment *string `json:"environment,omitempty"`
	// Note 那一句结论（含函数名，属内容级）：看的人没有 profiles.read 时为 null 且 Locked
	Note   *ProfileNote `json:"note"`
	Locked bool         `json:"locked"`
	// Expired 剖析过了保留期已删（ProfileID 照留，别的为空）
	Expired bool `json:"expired"`
}

// Redacted 按看的人能看什么裁剪出的副本（不改原对象）。
// operators=false：去掉批准人与每一步的操作人；reasoning=false：调查给出的方案清空 AI 写的标题与理由并标 ReasonHidden
// （容量页、规则建的方案，标题与理由由规则生成，不裁）；profiles=false：抓剖析的结论（含函数名）去掉并标 Locked
func (p *ActionPlan) Redacted(operators, reasoning, profiles bool) *ActionPlan {
	cp := *p
	if !profiles && p.Result != nil {
		r := *p.Result
		r.Note, r.Locked = nil, true
		cp.Result = &r
	}
	if !operators {
		cp.ApprovedBy = ""
		cp.Steps = make([]PlanStep, len(p.Steps))
		for i, st := range p.Steps {
			st.Actor, st.Note = "", "" // 核实时写的那句话与谁写的同一档
			cp.Steps[i] = st
		}
	}
	if !reasoning && p.Source == PlanSourceInvestigation {
		cp.Title, cp.Rationale, cp.Evidence, cp.ReasonHidden = "", "", nil, true
	}
	return &cp
}

// PlanEvidence 给一条改动当依据的判断（来源报告里证实了的那一条）
type PlanEvidence struct {
	Key       string `json:"key"` // 那条判断在报告里的标识；以前的报告没有，为空串
	Statement string `json:"statement"`
	Basis     string `json:"basis"`     // 查到了什么
	EntityKey string `json:"entityKey"` // 那条判断说的是哪个对象
}

// 放不放得下
const (
	FitsYes     = "yes"
	FitsNo      = "no"
	FitsUnknown = "unknown" // 节点的可分配量没采到
)

// PlanLimitBelowRequest 改完后上限低于申请（K8s 不接受，Agent 也会拒绝执行）；参数 key、request、limit
const PlanLimitBelowRequest = "plan.limit_below_request"

// PlanImpact 批准前看「会发生什么」：按现在的快照算，只给待批准的方案
type PlanImpact struct {
	// Recreate 会被替换的 Pod 个数（重启、换镜像、改资源、回滚）；Add / Remove 调副本数多出 / 少掉的
	Recreate int `json:"recreate"`
	Add      int `json:"add"`
	Remove   int `json:"remove"`
	// PodCPUMilli / PodMemoryBytes 改完后一个 Pod 申请的 CPU（毫核）与内存（字节）
	PodCPUMilli    int64 `json:"podCpuMilli"`
	PodMemoryBytes int64 `json:"podMemoryBytes"`
	// Need 要在现有空位上同时放下的新 Pod 个数：调大副本 = 多出的；Deployment 滚动更新 = 最多同时多出的个数（maxSurge）；
	// 先删后建（StatefulSet、DaemonSet、Deployment 的 Recreate）为 0，改看每个 Pod 在原节点上腾出旧的申请后放不放得下
	Need int `json:"need"`
	// Fits yes / no / unknown
	Fits string `json:"fits"`
	// Room 能放新 Pod 的节点（就绪、没封锁）现在空出的申请量，与按改完的 Pod 还能放几个（-1 = 改完的 Pod 什么都不申请）
	Room []PlanNodeRoom `json:"room"`
	// Short 先删后建时放不下的节点
	Short    []string `json:"short"`
	Warnings []Phrase `json:"warnings"`
}

// PlanNodeRoom 一个节点现在空出的申请量
type PlanNodeRoom struct {
	Node            string `json:"node"`
	CPUFreeMilli    int64  `json:"cpuFreeMilli"`
	MemoryFreeBytes int64  `json:"memoryFreeBytes"`
	Fits            int    `json:"fits"`
}

// PlanHPA 管这个对象的 HPA（快照里的现值）
type PlanHPA struct {
	Name            string `json:"name"`
	MinReplicas     int32  `json:"minReplicas"`
	MaxReplicas     int32  `json:"maxReplicas"`
	CurrentReplicas int32  `json:"currentReplicas"`
	DesiredReplicas int32  `json:"desiredReplicas"`
}

// PlanArgo 方案改的对象归 Argo CD 管（按应用的同步策略决定照常执行还是只给出 git 里该改的字段）
type PlanArgo struct {
	// App 应用（命名空间/名字；读不到应用时只有名字）
	App string `json:"app"`
	// PolicyKnown 读到了它的同步策略（读不到时不拦，页面提醒）
	PolicyKnown bool `json:"policyKnown"`
	AutoSync    bool `json:"autoSync"`
	SelfHeal    bool `json:"selfHeal"`
	// Blocked 开了自动同步或自动纠偏、这个改动又会改清单：很快会被改回（方案不执行，去 git 里改；资源页的操作只提醒）
	Blocked bool `json:"blocked"`
	// Reverted 没开自动同步与自动纠偏、这个改动会改清单：照常生效，但下次同步会改回 git 里的样子
	Reverted bool `json:"reverted"`
	// GitEdits 要让改动留下来，git 里该改的字段；不改清单的改动（重启）为空
	GitEdits []PlanGitEdit `json:"gitEdits"`
	// RepoURL / Path 清单在哪个仓库的哪个目录（读不到应用时为空）
	RepoURL string `json:"repoUrl"`
	Path    string `json:"path"`
}

// PlanGitEdit git 里的一个字段改成什么（Field 是对象里的路径，容器按名字写成 containers[name=…]）
type PlanGitEdit struct {
	Field string `json:"field"`
	Value string `json:"value"`
}
