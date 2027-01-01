package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

const (
	k6Subject = "sim/cronjob/k6"
	k6Pod     = "sim/pod/k6-1-x"
)

// k6JobSnap CronJob sim/k6 名下一个 Job、一个 Pod（单容器）
func k6JobSnap(phase string, container cluster.PodContainerDetail) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		ClusterID: mergeCluster,
		Nodes:     []cluster.Node{{Summary: cluster.NodeSummary{Name: "n1"}}},
		CronJobs:  []cluster.CronJob{{CommonMeta: kube.CommonMeta{Namespace: "sim", Name: "k6"}}},
		Jobs:      []cluster.Job{{CommonMeta: kube.CommonMeta{Namespace: "sim", Name: "k6-1", OwnerKind: "CronJob", OwnerName: "k6"}}},
		Pods: []cluster.Pod{{
			Summary:    cluster.PodSummary{Namespace: "sim", Name: "k6-1-x", OwnerKind: "Job", OwnerName: "k6-1", NodeName: "n1"},
			Status:     cluster.PodStatus{Phase: phase},
			Containers: []cluster.PodContainerDetail{container},
		}},
	}
}

// 跑了很久的 Job Pod 结束：按 Agent 默认的 10 秒一份快照，先跑满 120 份（「在不在运行」走完 100 个点的冷启动），
// 再喂 15 份结束后的快照。这个 CronJob 之前升级过一起事件、正在恢复观察（风险一过 0.2 立即复发）。
// 正常跑完（含中途 OOM 过一次、原地重启后跑完的）：Pod 没有风险，事件不复发；失败结束（对照）：照常算异常，事件复发
func TestOnSnapshot_FinishedJobPod(t *testing.T) {
	const snapshotInterval = 10 * time.Second
	// 开跑后不久 OOM 过一次、原地重启（restartPolicy=OnFailure），之后一直正常跑
	longAgo := time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	oomEarly := func(state, reason string, ready bool) cluster.PodContainerDetail {
		return cluster.PodContainerDetail{Name: "k6", State: state, StateReason: reason, Ready: ready,
			RestartCount: 1, LastTerminationReason: "OOMKilled", LastTerminationTime: longAgo}
	}
	cases := []struct {
		name        string
		running     cluster.PodContainerDetail
		phase       string
		finished    cluster.PodContainerDetail
		wantFlagged bool
	}{
		{"正常跑完",
			cluster.PodContainerDetail{Name: "k6", State: "running", Ready: true},
			"Succeeded", cluster.PodContainerDetail{Name: "k6", State: "terminated", StateReason: "Completed"}, false},
		{"中途 OOM 过、之后正常跑完",
			oomEarly("running", "", true),
			"Succeeded", oomEarly("terminated", "Completed", false), false},
		{"失败结束",
			cluster.PodContainerDetail{Name: "k6", State: "running", Ready: true},
			"Failed", cluster.PodContainerDetail{Name: "k6", State: "terminated", StateReason: "Error"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newMergeEngine(t)
			var changes []aiops.TransitionKind
			m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
				if tr.SubjectKey == k6Subject {
					changes = append(changes, tr.Kind)
				}
			})
			feed := func(snap *cluster.ClusterSnapshot) {
				if err := m.store.SetSnapshot(mergeCluster, snap); err != nil {
					t.Fatal(err)
				}
				m.OnSnapshot(mergeCluster)
				m.clock = m.clock.Add(snapshotInterval)
			}

			for i := 0; i < 120; i++ {
				feed(k6JobSnap("Running", tc.running))
			}
			if n := m.baselineCount(k6Pod, "is_running"); n <= int64(aiops.ColdStartMinCount) {
				t.Fatalf("前提：is_running 应已走完冷启动，实际学了 %d 个点", n)
			}
			if len(changes) != 0 {
				t.Fatalf("前提：跑的过程中不该有事件变化，实际 %v", changes)
			}
			m.sm.RestoreEntry(&aiops.StateMachineEntry{
				ClusterID: mergeCluster, SubjectKey: k6Subject, CurrentState: aiops.StateRecovery, IncidentID: "inc-k6",
				ReachedIncident: true, Severity: "high", PeakRisk: 0.6, RootCause: k6Pod, RecoveryStartedAt: m.clock.Unix(),
			})

			var peak float64
			for i := 0; i < 15; i++ {
				feed(k6JobSnap(tc.phase, tc.finished))
				if r := m.scorer.GetEntityRisk(mergeCluster, k6Pod); r != nil && r.RFinal > peak {
					peak = r.RFinal
				}
			}

			if !tc.wantFlagged {
				if peak != 0 {
					t.Errorf("正常跑完的 Pod 不该有风险，实际最高 %.2f", peak)
				}
				if len(changes) != 0 {
					t.Errorf("正常跑完不该让事件有变化，实际 %v", changes)
				}
				return
			}
			if peak <= 0.2 {
				t.Errorf("失败结束应照常算异常（风险过 0.2），实际最高 %.2f", peak)
			}
			if len(changes) != 1 || changes[0] != aiops.TransitionRecurred {
				t.Errorf("失败结束应让恢复观察中的事件复发，实际 %v", changes)
			}
		})
	}
}
