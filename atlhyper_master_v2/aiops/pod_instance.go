package aiops

import (
	"fmt"
	"time"
)

// NoTerminationRecord 容器重启 0 次、也没有上一次结束的记录时的写法（后台分析上下文、同类 Pod、AI 的 Pod 要点共用）。
// 重启次数与上一次结束的记录跟着 Pod 实例走：Pod 被删掉重建（同名也一样）后从 0 算、没有记录，
// 之前的实例被结束过也看不到 —— 只能说这个实例上没有，⛔ 不写成「没有被结束过」
const NoTerminationRecord = "没有上一次结束的记录（只说明这个 Pod 实例上没有，不等于没被结束过）"

// HasNoTerminationRecord 容器重启 0 次且没有上一次结束的原因
func HasNoTerminationRecord(restarts int32, lastReason string) bool {
	return restarts == 0 && lastReason == ""
}

// DescribePodInstance 这个 Pod 实例从什么时候起有：创建时刻（UTC）。since 为所看时间段的起点（sinceWhat 是它的叫法，如「这次事件开始」）：
// 创建晚于它时写明是在那之后创建的（可能被删掉重建过），之前实例的结束记录看不到；早于它时只写「早于」；
// since 为零（调用方不知道要看哪一段）时把这条规则写给读的人。createdAt 为零时照实写不知道
func DescribePodInstance(createdAt, since time.Time, sinceWhat string) string {
	if createdAt.IsZero() {
		return "Pod 的创建时刻不知道（之前有没有被删掉重建过看不出）"
	}
	created := createdAt.UTC().Format(time.RFC3339)
	switch {
	case since.IsZero():
		return fmt.Sprintf("Pod 创建于 %s（要看的时间段早于这个时刻时：这个 Pod 是在那之后创建的，可能被删掉重建过，之前实例的结束记录在这里看不到）", created)
	case createdAt.After(since):
		return fmt.Sprintf("Pod 创建于 %s，晚于%s（%s）：这个 Pod 是在那之后创建的（可能被删掉重建过），之前实例的结束记录在这里看不到",
			created, sinceWhat, since.UTC().Format(time.RFC3339))
	default:
		return fmt.Sprintf("Pod 创建于 %s（早于%s）", created, sinceWhat)
	}
}
