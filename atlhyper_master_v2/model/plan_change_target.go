// atlhyper_master_v2/model/plan_change_target.go
// 改动的对象与容器对照集群最新快照：名字合法但集群里没有时，交报告就退回（不等到执行才失败）
package model

// 没核对的原因（ChangeTargetCheck.Skipped）：核对不了时放行，⛔ 不当成「不在」
const (
	TargetCheckNoSnapshot   = "no_snapshot"   // 这个集群还没有快照
	TargetCheckNotCollected = "not_collected" // 这一类工作负载这一轮没采到（列表是沿用上一轮的或空的）
)

// 回到上一次的镜像定不出镜像的原因（ChangeTargetCheck.Rollback）
const (
	TargetRollbackNotFirst  = "not_first_container" // 要回滚的不是第一个容器（版本历史里只记了第一个容器的镜像）
	TargetRollbackNoHistory = "no_history"          // 名下的 ReplicaSet 里没有与现在不同的镜像
)

// ChangeTargetCheck 改动的对象与容器对照集群最新快照的结果
type ChangeTargetCheck struct {
	// Skipped 没核对的原因（TargetCheck*）；核对了为空串
	Skipped string
	// TargetMissing 快照里没有这个对象
	TargetMissing bool
	// ContainerMissing 对象在，但要改的容器不是它的容器（不改容器的改动为 false）
	ContainerMissing bool
	// ContainerIsSidecar 要改的容器是它的 sidecar（写在初始化容器里）：现在只能改主容器。这时 ContainerMissing 也为 true（同样不执行）
	ContainerIsSidecar bool
	// OwnWorkload 对象是 AtlHyper 自己的工作负载，而这种改动对它不做（换镜像、回到上一次的镜像、改副本数）：不建方案、不执行。
	// 这时别的几项不再核对
	OwnWorkload bool
	// Containers 对象实际有的容器名（Pod 模板里的顺序）；对象不在时为空
	Containers []string
	// SameNameKinds 对象不在时：同一命名空间里同名的别的工作负载类型（类型写错了）
	SameNameKinds []string
	// Siblings 对象不在时：同一命名空间里这一类的对象名（按名字排）
	Siblings []string
	// Rollback 回到上一次的镜像：对象与容器都在、却定不出镜像的原因（TargetRollback*）；定得出、不是回滚、
	// 或 ReplicaSet 这一轮没采到而判不了有没有别的镜像时为空串。不算进 Missing
	Rollback string
	// CurrentImage Rollback 为 no_history 时第一个容器现在的镜像
	CurrentImage string
}

// Missing 核对了且对象或容器不在
func (c ChangeTargetCheck) Missing() bool { return c.TargetMissing || c.ContainerMissing }

// ChangesContainer 这种改动要指定容器（换镜像、改资源、回到上一次的镜像）
func (c PlanChange) ChangesContainer() bool {
	return c.Kind == ChangeUpdateImage || c.Kind == ChangeSetResources || c.Kind == ChangeRollbackImage
}
