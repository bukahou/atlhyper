// atlhyper_master_v2/model/action_plan.go
// 方案（A1）：一个具体改动 → 批准 → 执行 → 观察 → 达标或改回去
package model

import (
	"errors"
	"fmt"
	"slices"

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
)

// 方案步骤的说明代码（PlanStep.Code；通知按它写结果的句子）
const (
	PlanCodeCriteriaMet    = "criteria_met"
	PlanCodeCriteriaNotMet = "criteria_not_met"
	PlanCodeCommandFailed  = "command_failed"
	PlanCodeResumed        = "resumed" // Master 重启后接着观察
	// PlanCodeNotDelivered 指令到时限没被 Agent 取走、已撤回：什么都没改
	PlanCodeNotDelivered = "not_delivered"
	// PlanCodeResultUnknown 指令已被取走、结果没回来：照常观察
	PlanCodeResultUnknown = "result_unknown"
	// PlanCodeChangedElsewhere 观察期内对象被别处改过：不自动改回，要人看
	PlanCodeChangedElsewhere = "changed_elsewhere"
	// PlanCodeNoData 观察期满后一直读不到快照：没法判，不改回
	PlanCodeNoData = "no_data"
	// PlanCodeTargetMissing 对象不在了
	PlanCodeTargetMissing = "target_missing"
	// PlanCodeIncidentClosed 方案挂的事件已关闭，还没批准的方案作废
	PlanCodeIncidentClosed = "incident_closed"
	// PlanCodeNotApprovedInTime 不挂在事件上的方案到期没人批准，作废
	PlanCodeNotApprovedInTime = "not_approved_in_time"
	// PlanCodeSuperseded 同一事件有了新的调查结论：更早报告里还待批准的方案作废
	PlanCodeSuperseded = "superseded"
	// PlanCodeRolloutDone 滚动完成，从这一刻起盯（有服务指标条件时；状态仍是观察中）
	PlanCodeRolloutDone = "rollout_done"
	// PlanCodeTooFewRequests 判定窗口里请求太少，没法判延迟 / 错误率：不改回
	PlanCodeTooFewRequests = "too_few_requests"
)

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
)

// PlanChangeKinds 所有改动类型（规格的枚举、交报告工具的枚举都与它一致）
var PlanChangeKinds = []string{ChangeScale, ChangeUpdateImage, ChangeRestart, ChangeSetResources, ChangeRollbackImage}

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
	// ErrPlanArgoManaged 对象归 Argo CD 管且开了自动同步或自动纠偏，这个改动会改清单：执行了也会被改回去，要去 git 里改
	ErrPlanArgoManaged = errors.New("对象归 Argo CD 管且开了自动同步或自动纠偏，改动会被改回去，请在 git 里改")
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
}

// Validate 按 kind 校验；参数校验与 Agent 执行前用的是同一套（model_v3/command）
func (c PlanChange) Validate() error {
	kindOK := false
	for _, k := range PlanTargetKinds {
		kindOK = kindOK || c.Target.Kind == k
	}
	if !kindOK {
		return fmt.Errorf("target.kind 只能是 %v，收到 %q", PlanTargetKinds, c.Target.Kind)
	}
	if c.Target.Namespace == "" || c.Target.Name == "" {
		return errors.New("target.namespace 与 target.name 都要给")
	}
	if err := command.ValidateTarget(c.Target.Namespace, c.Target.Name); err != nil {
		return err
	}
	action, params, err := c.Command()
	if err != nil {
		return err
	}
	if err := command.CheckTargetKind(action, c.Target.Kind); err != nil {
		return err
	}
	if c.Kind == ChangeRollbackImage {
		return c.validateRollback()
	}
	if v, ok := params.(interface{ Validate() error }); ok {
		return v.Validate()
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
	}
	return "", nil, fmt.Errorf("未知的改动类型 %q", c.Kind)
}

// RollbackKinds 有版本历史、能「回到上一次的镜像」的对象类型
var RollbackKinds = []string{"Deployment"}

// ChangeTargetKinds 这种改动能对哪些对象类型做（方案校验、白名单校验、设置页的可选项都按它）
func ChangeTargetKinds(change string) []string {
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

// validateRollback 回到上一次的镜像：只对有版本历史的对象、容器必填、请求里不给镜像（建方案时从历史里定，见 actions）
func (c PlanChange) validateRollback() error {
	if !slices.Contains(RollbackKinds, c.Target.Kind) {
		return fmt.Errorf("rollback_image 只能对 %v 做（要有版本历史），收到 %q", RollbackKinds, c.Target.Kind)
	}
	if c.Container == "" {
		return errors.New("rollback_image 要给 container")
	}
	if c.Image != "" || c.Replicas != nil || len(c.Requests) > 0 || len(c.Limits) > 0 {
		return errors.New("rollback_image 只带 container（镜像由版本历史定）")
	}
	return nil
}

// 改不回去的原因（ActionPlan.IrreversibleReason）
const (
	PlanIrreversibleRestart       = "restart"        // 重启做了就做了，只能观察
	PlanIrreversibleUnset         = "unset_before"   // 改的项里有原来没设值的，改回去没法把它删掉
	PlanIrreversibleTargetMissing = "target_missing" // 对象或容器不在快照里，记不下原值
)

// Reversible 这种改动能不能改回去（重启做了就做了，只能观察）；具体到某个对象还要看原值，见 actions
func (c PlanChange) Reversible() bool {
	return c.Kind != ChangeRestart
}

// EntityKey 改动对象的实体键（与 AIOps 同一写法：namespace/类型小写/名字）
func (c PlanChange) EntityKey() string {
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
	Argo         *PlanArgo       `json:"argo"`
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
}

// Redacted 按看的人能看什么裁剪出的副本（不改原对象）。
// operators=false：去掉批准人与每一步的操作人；reasoning=false：调查给出的方案清空 AI 写的标题与理由并标 ReasonHidden
// （容量页建的方案，标题与理由由规则生成，不裁）
func (p *ActionPlan) Redacted(operators, reasoning bool) *ActionPlan {
	cp := *p
	if !operators {
		cp.ApprovedBy = ""
		cp.Steps = make([]PlanStep, len(p.Steps))
		for i, st := range p.Steps {
			st.Actor = ""
			cp.Steps[i] = st
		}
	}
	if !reasoning && p.Source == PlanSourceInvestigation {
		cp.Title, cp.Rationale, cp.ReasonHidden = "", "", true
	}
	return &cp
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
