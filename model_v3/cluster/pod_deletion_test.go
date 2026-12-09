package cluster

import (
	"testing"
	"time"
)

// 正在被删除：K8s 的 deletionTimestamp 是宽限到期的时刻，发起删除的时刻要减去宽限秒数
func TestPodDeletion(t *testing.T) {
	deadline := time.Date(2026, 12, 9, 6, 7, 53, 0, time.UTC)
	grace := int64(600)
	zero := int64(0)

	if _, ok := (&Pod{}).Deletion(); ok {
		t.Error("没有 deletionTimestamp 的不算正在删除（旧 Agent 不带这一项时也是这样）")
	}

	d, ok := (&Pod{Summary: PodSummary{DeletionTimestamp: &deadline, DeletionGracePeriodSeconds: &grace}}).Deletion()
	if !ok || !d.RequestedAt.Equal(deadline.Add(-10*time.Minute)) || !d.Deadline.Equal(deadline) || d.GraceSeconds != 600 {
		t.Errorf("宽限 600 秒：%+v %v", d, ok)
	}

	for name, g := range map[string]*int64{"不知道宽限": nil, "宽限 0": &zero} {
		d, ok := (&Pod{Summary: PodSummary{DeletionTimestamp: &deadline, DeletionGracePeriodSeconds: g}}).Deletion()
		if !ok || !d.RequestedAt.Equal(deadline) || d.GraceSeconds != 0 {
			t.Errorf("%s：%+v %v", name, d, ok)
		}
	}

	// 别的时区写的时刻统一成 UTC
	local := deadline.In(time.FixedZone("JST", 9*3600))
	if d, _ := (&Pod{Summary: PodSummary{DeletionTimestamp: &local}}).Deletion(); d.Deadline.Location() != time.UTC {
		t.Errorf("到期时刻不是 UTC：%v", d.Deadline)
	}
}
