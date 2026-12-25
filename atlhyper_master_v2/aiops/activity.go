package aiops

import "time"

// ActivityKind 事件处理过程中的一步：人或 AtlHyper 做了什么（不是检测到的变化，那些是 IncidentTransition）
type ActivityKind string

const (
	ActivityClaimed   ActivityKind = "owner_claimed"      // 认领（已有人时是接过来）
	ActivityHandedOff ActivityKind = "owner_handed_off"   // 转交
	ActivityReleased  ActivityKind = "owner_released"     // 放手
	ActivityPlanAuto  ActivityKind = "plan_auto_executed" // 3 档白名单里的方案，AtlHyper 没等批准就执行了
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
	ActivityClaimed, ActivityHandedOff, ActivityReleased, ActivityPlanAuto,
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
type PlanRepository struct{ From, To string }

// ActivityListener 订阅事件处理的每一步（通知模块）。回调只入队、立即返回
type ActivityListener func(IncidentActivity)
