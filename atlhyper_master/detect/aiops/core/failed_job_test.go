package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

// jobRun 一个 Job 某一刻的样子（在快照里怎么出现）
type jobRun struct {
	name     string
	owner    string // 所属定时任务；空 = 独立的 Job
	active   int32
	complete bool
	failedAt time.Time // 非零 = 判定失败的时刻
	pod      string    // 失败的 Pod 还留着时的 Pod 状态（Running / Failed）；空 = 没有 Pod（OnFailure 超限后 Pod 被删）
}

func jobSnapshot(at time.Time, runs ...jobRun) *cluster.ClusterSnapshot {
	snap := &cluster.ClusterSnapshot{
		ClusterID: mergeCluster, FetchedAt: at,
		Nodes:    []cluster.Node{{Summary: cluster.NodeSummary{Name: "n1"}}},
		CronJobs: []cluster.CronJob{{CommonMeta: kube.CommonMeta{Namespace: "sim", Name: "load"}}},
		// 集群里总有别的在跑的 Pod
		Pods: []cluster.Pod{{
			Summary:    cluster.PodSummary{Namespace: "web", Name: "web-1", NodeName: "n1"},
			Status:     cluster.PodStatus{Phase: "Running"},
			Containers: []cluster.PodContainerDetail{{Name: "web", State: "running", Ready: true}},
		}},
	}
	for _, r := range runs {
		job := cluster.Job{CommonMeta: kube.CommonMeta{Namespace: "sim", Name: r.name}, Active: r.active, Complete: r.complete}
		if r.owner != "" {
			job.OwnerKind, job.OwnerName = "CronJob", r.owner
		}
		if !r.failedAt.IsZero() {
			job.Failed = 1
			job.Conditions = []cluster.WorkloadCondition{{Type: cluster.JobConditionFailed, Status: "True", Reason: "BackoffLimitExceeded",
				Message: "Job has reached the specified backoff limit", LastTransitionTime: r.failedAt.UTC().Format(time.RFC3339)}}
		}
		snap.Jobs = append(snap.Jobs, job)
		if r.pod != "" {
			c := cluster.PodContainerDetail{Name: "runner", State: "running", Ready: true}
			if r.pod == "Failed" {
				c = cluster.PodContainerDetail{Name: "runner", State: "terminated", StateReason: "Error"}
			}
			snap.Pods = append(snap.Pods, cluster.Pod{
				Summary:    cluster.PodSummary{Namespace: "sim", Name: r.name + "-x", OwnerKind: "Job", OwnerName: r.name, NodeName: "n1"},
				Status:     cluster.PodStatus{Phase: r.pod},
				Containers: []cluster.PodContainerDetail{c},
			})
		}
	}
	return snap
}

// 按 Agent 默认的 10 秒一份快照喂 Job 的各种样子，看事件怎么变：
// 失败（Never 留着失败的 Pod、OnFailure 超限 Pod 已删）→ 2 分钟后建事件、主体是定时任务、源头是那个 Job，几分钟内升级；
// 独立的 Job 过了窗口、定时任务有了更晚的成功 → 恢复观察（不会因为失败的 Job 留在历史里一直开着）。
// 还在跑的、正常跑完的、历史里很久以前的失败：事件不变
func TestOnSnapshot_FailedJob(t *testing.T) {
	const interval = 10 * time.Second
	start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	longAgo := start.Add(-30 * 24 * time.Hour)
	cases := []struct {
		name        string
		runs        func(now, failedAt time.Time) []jobRun
		wantSubject string // 空 = 不该有事件
		wantRoot    string
	}{
		{"Never：失败的 Pod 留着", func(now, failedAt time.Time) []jobRun {
			return []jobRun{{name: "load-2", owner: "load", failedAt: failedAt, pod: "Failed"}}
		}, "sim/cronjob/load", "sim/job/load-2"},
		{"OnFailure：超限后 Pod 已删", func(now, failedAt time.Time) []jobRun {
			return []jobRun{{name: "load-2", owner: "load", failedAt: failedAt}}
		}, "sim/cronjob/load", "sim/job/load-2"},
		{"独立的 Job（没有定时任务）", func(now, failedAt time.Time) []jobRun {
			return []jobRun{{name: "migrate", failedAt: failedAt}}
		}, "sim/job/migrate", "sim/job/migrate"},
		{"还在跑", func(now, failedAt time.Time) []jobRun {
			return []jobRun{{name: "load-2", owner: "load", active: 1, pod: "Running"}}
		}, "", ""},
		{"正常跑完", func(now, failedAt time.Time) []jobRun {
			return []jobRun{{name: "load-2", owner: "load", complete: true}}
		}, "", ""},
		{"历史里很久以前的失败 + 这一轮在跑", func(now, failedAt time.Time) []jobRun {
			return []jobRun{{name: "load-1", owner: "load", failedAt: longAgo}, {name: "load-2", owner: "load", active: 1, pod: "Running"}}
		}, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMergeEngine(t)
			m.clock = start
			m.scorer.SetClock(func() time.Time { return m.clock })
			type change struct {
				kind     aiops.TransitionKind
				subject  string
				root     string
				afterMin float64
			}
			var changes []change
			m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
				changes = append(changes, change{tr.Kind, tr.SubjectKey, tr.RootCause, m.clock.Sub(start).Minutes()})
			})
			failedAt := start
			for m.clock.Before(start.Add(40 * time.Minute)) {
				snap := jobSnapshot(m.clock, tc.runs(m.clock, failedAt)...)
				success := start.Add(-24 * time.Hour) // 定时任务昨天成功过，失败一刻钟后补跑又成功
				if m.clock.Sub(failedAt) >= 15*time.Minute {
					success = failedAt.Add(15 * time.Minute)
				}
				snap.CronJobs[0].LastSuccessfulTime = &success
				if err := m.store.SetSnapshot(mergeCluster, snap); err != nil {
					t.Fatal(err)
				}
				m.OnSnapshot(mergeCluster)
				m.clock = m.clock.Add(interval)
			}

			if tc.wantSubject == "" {
				if len(changes) != 0 {
					t.Errorf("事件不该有变化，实际 %+v", changes)
				}
				return
			}
			t.Logf("事件的变化（分钟）：%+v", changes)
			var kinds []aiops.TransitionKind
			for _, c := range changes {
				kinds = append(kinds, c.kind)
				if c.subject != tc.wantSubject {
					t.Errorf("主体 = %q，want %q（%+v）", c.subject, tc.wantSubject, c)
				}
			}
			if len(changes) < 3 || changes[0].kind != aiops.TransitionCreated || changes[1].kind != aiops.TransitionEscalated ||
				changes[2].kind != aiops.TransitionRecoveryStarted {
				t.Fatalf("应依次建事件、升级、进入恢复观察，实际 %v", kinds)
			}
			if c := changes[0]; c.afterMin > 3 || c.root != tc.wantRoot {
				t.Errorf("建事件：%+v（应在 3 分钟内、源头是 %s）", c, tc.wantRoot)
			}
			if c := changes[1]; c.afterMin > 10 {
				t.Errorf("升级太晚：%+v", c)
			}
			if c := changes[2]; c.afterMin < 15 {
				t.Errorf("失败的信号窗口内不该恢复：%+v", c)
			}
			if len(changes) != 3 {
				t.Errorf("恢复观察之后不该再有变化（失败的 Job 留在历史里），实际 %v", kinds)
			}
		})
	}
}
