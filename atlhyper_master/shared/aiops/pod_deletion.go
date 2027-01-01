package aiops

import (
	"fmt"
	"time"

	"AtlHyper/model_v3/cluster"
)

// DescribePodDeletion 正在被删除的写法（检测原文的附注、后台分析上下文、AI 的 Pod 要点共用）：
// 发起删除的时刻、宽限多久、到期时刻（到期仍未结束的容器会被强制结束），时刻都是 UTC
func DescribePodDeletion(d cluster.PodDeletion) string {
	if d.GraceSeconds == 0 {
		return fmt.Sprintf("Pod 正在被删除（自 %s 起，没有宽限期）", d.RequestedAt.UTC().Format(time.RFC3339))
	}
	return fmt.Sprintf("Pod 正在被删除（自 %s 起，宽限 %d 秒，到 %s 仍未结束会被强制结束）",
		d.RequestedAt.UTC().Format(time.RFC3339), d.GraceSeconds, d.Deadline.UTC().Format(time.RFC3339))
}
