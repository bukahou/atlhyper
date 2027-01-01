package core

import (
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// cronWorld 每晚一次的定时任务：两点的那次失败，各情形在失败半小时后变一次
type cronWorld struct {
	name string
	// after 失败半小时之后快照变成什么样；nil = 不变
	after func(snap *cluster.ClusterSnapshot, now time.Time)
	// restart 失败四十分钟时主控重启
	restart bool
	want    []aiops.TransitionKind
}

// 定时任务失败开的事件挂到它下一次成功：失败的 Job 一直留着、被清理掉（到了保留时间、人删的）、主控重启都一样；
// 补跑成功、暂停、删掉之后收掉
func TestOnSnapshot_CronFailureUntilNextSuccess(t *testing.T) {
	start := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	yesterday := start.Add(-24 * time.Hour)
	stays := []aiops.TransitionKind{aiops.TransitionCreated, aiops.TransitionEscalated}
	clears := append(slices.Clone(stays), aiops.TransitionRecoveryStarted)
	cleaned := func(snap *cluster.ClusterSnapshot, _ time.Time) { snap.Jobs = nil }
	for _, tc := range []cronWorld{
		{name: "没人管", want: stays},
		{name: "主控重启", restart: true, want: stays},
		{name: "失败的 Job 被清理了", after: cleaned, want: stays},
		{name: "失败的 Job 被清理了，主控又重启", after: cleaned, restart: true, want: stays},
		{name: "清理之后补跑成功", want: clears, after: func(snap *cluster.ClusterSnapshot, now time.Time) {
			snap.Jobs = nil
			done := start.Add(35 * time.Minute)
			snap.CronJobs[0].LastSuccessfulTime = &done
		}},
		{name: "补跑成功", want: clears, after: func(snap *cluster.ClusterSnapshot, now time.Time) {
			done := start.Add(35 * time.Minute)
			snap.CronJobs[0].LastSuccessfulTime = &done
		}},
		{name: "暂停了", want: clears, after: func(snap *cluster.ClusterSnapshot, _ time.Time) { snap.CronJobs[0].Suspend = true }},
		{name: "暂停了，Job 也清理了", want: clears, after: func(snap *cluster.ClusterSnapshot, _ time.Time) {
			snap.Jobs, snap.CronJobs[0].Suspend = nil, true
		}},
		{name: "定时任务没采到，Job 还在", want: stays, after: func(snap *cluster.ClusterSnapshot, _ time.Time) {
			snap.CronJobs, snap.StaleKinds = nil, []cluster.StaleKind{{Kind: cluster.StaleKindCronJobs, Unavailable: true}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := openIncidentRepo(t)
			m := newMergeEngineOn(t, repo)
			m.clock = start
			var kinds []aiops.TransitionKind
			wire := func() {
				m.scorer.SetClock(func() time.Time { return m.clock })
				m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
					kinds = append(kinds, tr.Kind)
					if tr.SubjectKey != "sim/cronjob/load" {
						t.Errorf("主体 = %s", tr.SubjectKey)
					}
				})
			}
			wire()
			restarted := false
			for ; m.clock.Before(start.Add(2 * time.Hour)); m.clock = m.clock.Add(30 * time.Second) {
				if tc.restart && !restarted && m.clock.Sub(start) >= 40*time.Minute {
					restarted = true
					now := m.clock
					m = newMergeEngineOn(t, repo)
					m.clock = now
					if err := m.reloadActiveIncidents(t.Context()); err != nil {
						t.Fatal(err)
					}
					wire()
				}
				snap := jobSnapshot(m.clock, jobRun{name: "load-2", owner: "load", failedAt: start})
				snap.CronJobs[0].LastScheduleTime, snap.CronJobs[0].LastSuccessfulTime = &start, &yesterday
				if tc.after != nil && m.clock.Sub(start) >= 30*time.Minute {
					tc.after(snap, m.clock)
				}
				if err := m.store.SetSnapshot(mergeCluster, snap); err != nil {
					t.Fatal(err)
				}
				m.OnSnapshot(mergeCluster)
			}
			if !slices.Equal(kinds, tc.want) {
				t.Errorf("事件的变化 %v，要 %v", kinds, tc.want)
			}
		})
	}
}
