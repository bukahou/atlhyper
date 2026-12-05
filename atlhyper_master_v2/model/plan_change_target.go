// atlhyper_master_v2/model/plan_change_target.go
// 改动的对象与容器对照集群最新快照：名字合法但集群里没有时，交报告就退回（不等到执行才失败）
package model

// 没核对的原因（ChangeTargetCheck.Skipped）：核对不了时放行，⛔ 不当成「不在」
const (
	TargetCheckNoSnapshot   = "no_snapshot"   // 这个集群还没有快照
	TargetCheckNotCollected = "not_collected" // 这一类工作负载这一轮没采到（列表是沿用上一轮的或空的）
)

// ChangeTargetCheck 改动的对象与容器对照集群最新快照的结果
type ChangeTargetCheck struct {
	// Skipped 没核对的原因（TargetCheck*）；核对了为空串
	Skipped string
	// TargetMissing 快照里没有这个对象
	TargetMissing bool
	// ContainerMissing 对象在，但要改的容器不是它的容器（不改容器的改动为 false）
	ContainerMissing bool
	// Containers 对象实际有的容器名（Pod 模板里的顺序）；对象不在时为空
	Containers []string
	// SameNameKinds 对象不在时：同一命名空间里同名的别的工作负载类型（类型写错了）
	SameNameKinds []string
	// Siblings 对象不在时：同一命名空间里这一类的对象名（按名字排）
	Siblings []string
}

// Missing 核对了且对象或容器不在
func (c ChangeTargetCheck) Missing() bool { return c.TargetMissing || c.ContainerMissing }

// ChangesContainer 这种改动要指定容器（换镜像、改资源、回到上一次的镜像）
func (c PlanChange) ChangesContainer() bool {
	return c.Kind == ChangeUpdateImage || c.Kind == ChangeSetResources || c.Kind == ChangeRollbackImage
}
