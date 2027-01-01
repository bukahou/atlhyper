package cluster

import "time"

// PodDeletion 正在被删除的 Pod：什么时候发起的删除、宽限多久、什么时候到期（到期仍未结束的容器会被强制结束）
type PodDeletion struct {
	RequestedAt  time.Time // 发起删除的时刻（到期时刻 − 宽限秒数）
	GraceSeconds int64     // 宽限秒数；不知道时为 0
	Deadline     time.Time // 宽限期到期的时刻（K8s 的 deletionTimestamp）
}

// PodDeletionOf 由 K8s 的 deletionTimestamp（宽限期到期的时刻）与宽限秒数算出删除的情况；时刻统一成 UTC
func PodDeletionOf(deadline time.Time, graceSeconds *int64) PodDeletion {
	var grace int64
	if graceSeconds != nil && *graceSeconds > 0 {
		grace = *graceSeconds
	}
	deadline = deadline.UTC()
	return PodDeletion{RequestedAt: deadline.Add(-time.Duration(grace) * time.Second), GraceSeconds: grace, Deadline: deadline}
}

// Deletion Pod 正在被删除时给出删除的情况；没在删除（或 Agent 没带这一项）时 ok 为 false
func (p *Pod) Deletion() (PodDeletion, bool) {
	if p.Summary.DeletionTimestamp == nil {
		return PodDeletion{}, false
	}
	return PodDeletionOf(*p.Summary.DeletionTimestamp, p.Summary.DeletionGracePeriodSeconds), true
}
