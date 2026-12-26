package aiops

import "time"

// ActivityKind 事件处理过程中的一步：人或 AtlHyper 做了什么（不是检测到的变化，那些是 IncidentTransition）
type ActivityKind string

const (
	ActivityClaimed   ActivityKind = "owner_claimed"      // 认领（已有人时是接过来）
	ActivityHandedOff ActivityKind = "owner_handed_off"   // 转交
	ActivityReleased  ActivityKind = "owner_released"     // 放手
	ActivityPlanAuto  ActivityKind = "plan_auto_executed" // 3 档白名单里的方案，AtlHyper 没等批准就执行了
	// ActivityPlanWaiting 建好了方案、要人批准或要人去别处改（Waiting）
	ActivityPlanWaiting ActivityKind = "plan_waiting"
	// 方案执行后的结果
	ActivityPlanSucceeded      ActivityKind = "plan_succeeded"       // 观察期满，达标
	ActivityPlanFailed         ActivityKind = "plan_failed"          // 下发失败，或没达标又改不回去
	ActivityPlanRolledBack     ActivityKind = "plan_rolled_back"     // 没达标，已改回原值
	ActivityPlanRollbackFailed ActivityKind = "plan_rollback_failed" // 没达标，改回去也失败了
	// 改回去之后再盯一段的结果；恢复了的不另发（事件恢复时有自己的通知）
	ActivityPlanRollbackNotRecovered ActivityKind = "plan_rollback_not_recovered" // 改回后还没恢复
	ActivityPlanRollbackUnjudged     ActivityKind = "plan_rollback_unjudged"      // 改回后没法判断恢复没有
)

// ActivityKinds 全部种类（通知的送达记录、前端文案按它核对）
var ActivityKinds = []ActivityKind{
	ActivityClaimed, ActivityHandedOff, ActivityReleased, ActivityPlanAuto, ActivityPlanWaiting,
	ActivityPlanSucceeded, ActivityPlanFailed, ActivityPlanRolledBack, ActivityPlanRollbackFailed,
	ActivityPlanRollbackNotRecovered, ActivityPlanRollbackUnjudged,
}

// IncidentActivity 一起事件上发生的一步处理。字段都是结构化的，要写成句子的地方（通知）自己写
type IncidentActivity struct {
	Kind       ActivityKind
	IncidentID string
	At         time.Time
	Actor      string // 谁做的（显示名）；AtlHyper 自己做的为 atlhyper
	To         string // 转交给谁
	Note       string // 转交时的留言
	Plan       *PlanActivity
	Waiting    []WaitingPlan // 在等人的几份（ActivityPlanWaiting）；一次调查给的合在一起
}

// WaitingPlan 一份在等人的方案：等批准，或批准了也不会执行、要人去别处改（ManualEdit）
type WaitingPlan struct {
	ID         string `json:"id"`
	IncidentID string `json:"incidentId"` // 方案挂的事件：可能不是调查的那一起（改动的对象有自己的事件时挂那起）
	// ForIncident 是调查哪一起时给出的（人听说的是这一起）
	ForIncident string `json:"forIncident"`
	Title       string `json:"title,omitempty"`
	Target      string `json:"target"` // 改的对象（实体键）
	Kind        string `json:"kind"`   // 改动类型（model.Change*）
	Change      string `json:"change"` // 改动（model.PlanChange 的 JSON）
	// Superseded 有了新的调查结论就作废（调查给的；规则提的抓剖析不会）
	Superseded bool            `json:"superseded,omitempty"`
	Repository *PlanRepository `json:"repository,omitempty"` // 换镜像时镜像仓库也变了
	// ManualEdit 批准了也不会执行、要人去哪里改（model.PlanEdit*）；批准了就会执行的为空
	ManualEdit string        `json:"manualEdit,omitempty"`
	Git        *PlanGitPlace `json:"git,omitempty"` // 去 git 里改的：哪个仓库、哪些字段
	HPA        *PlanHPARange `json:"hpa,omitempty"` // 去改 HPA 的：是哪个、现在的范围
}

// PlanGitPlace git 里要改的地方；读不到仓库与目录时为空
type PlanGitPlace struct {
	Repo  string        `json:"repo,omitempty"`
	Path  string        `json:"path,omitempty"`
	Edits []PlanGitEdit `json:"edits"`
}

// PlanGitEdit 对象里的一个字段改成什么
type PlanGitEdit struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// PlanHPARange 管着这个对象的 HPA 与它现在的副本数范围
type PlanHPARange struct {
	Name    string `json:"name"`
	Min     int32  `json:"min"`
	Max     int32  `json:"max"`
	Current int32  `json:"current"`
}

// PlanActivity 方案那几种的内容
type PlanActivity struct {
	ID     string
	Title  string // 规则建的没有标题，为空：通知里写改动的叫法
	Target string // 对象，如 shop/deployment/api
	Code   string // 结果的说明代码（如 criteria_not_met、command_failed）；没有为空
	Change string // 改动类型（model.Change*；抓剖析的通知按它写）；没有为空
	// TakenOver 对象被谁接管了、所以停下；没有为 nil
	TakenOver *PlanTakenOver
	// Repository 换镜像时镜像仓库也变了；没变、不是换镜像时为 nil
	Repository *PlanRepository
	// Execution 这一步说的那条指令执行没有、凭什么知道的（model.PlanExec*）；抓剖析与读不到时为空
	Execution string
}

// PlanRepository 换镜像前后的镜像仓库（全名，不带标签）
type PlanRepository struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ActivityListener 订阅事件处理的每一步（通知模块）。回调只入队、立即返回
type ActivityListener func(IncidentActivity)
