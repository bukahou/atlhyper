package statemachine

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

func TestResumeHold(t *testing.T) {
	now := time.Unix(10_000, 0)
	for _, tc := range []struct {
		name string
		gap  time.Duration
		to   aiops.EntityState
		want time.Duration // 接着计的话，已经计了多久
	}{
		{"升级正在计，断了三分钟：停表", 3 * time.Minute, aiops.StateIncident, 2 * time.Minute},
		{"断了一刻钟：重新计", 15 * time.Minute, aiops.StateIncident, 0},
		{"恢复正在计，断了三分钟：重新计", 3 * time.Minute, aiops.StateRecovery, 0},
	} {
		entry := &aiops.StateMachineEntry{LastFreshAt: now.Add(-tc.gap).Unix(), ConditionMetSince: now.Add(-tc.gap - 2*time.Minute).Unix()}
		resumeHold(entry, tc.to, now)
		if got := now.Sub(time.Unix(entry.ConditionMetSince, 0)); got != tc.want {
			t.Errorf("%s：已计 %v，应是 %v", tc.name, got, tc.want)
		}
	}
}
