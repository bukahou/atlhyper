package cluster

import (
	"testing"
	"time"
)

// 正在被删除的 Pod 与 kubectl 一样写 Terminating，盖过容器的等待原因与阶段；没在删除的照旧
func TestDisplayStatus_Terminating(t *testing.T) {
	deadline := time.Date(2026, 12, 9, 6, 7, 53, 0, time.UTC)
	running := Pod{Status: PodStatus{Phase: "Running"}, Containers: []PodContainerDetail{{Name: "app", State: "running"}}}
	if got := running.DisplayStatus(); got != "Running" {
		t.Errorf("没在删除：%s", got)
	}

	deleting := running
	deleting.Summary.DeletionTimestamp = &deadline
	if got := deleting.DisplayStatus(); got != PodStatusTerminating {
		t.Errorf("在跑的 Pod 正在被删除：%s", got)
	}

	crashing := deleting
	crashing.Containers = []PodContainerDetail{{Name: "app", State: "waiting", StateReason: "CrashLoopBackOff"}}
	if got := crashing.DisplayStatus(); got != PodStatusTerminating {
		t.Errorf("容器在等待的 Pod 正在被删除，也写 Terminating：%s", got)
	}
}
