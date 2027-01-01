package incident

import (
	"context"
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 事件进行中的按轮记录：源头由状态机给，本轮的领头（滚动出来的健康新 Pod）不取代它，也不当 root_cause
func TestRecordActivity_KeepsSourceGivenByStateMachine(t *testing.T) {
	s, _ := openSQLiteStore(t)
	ctx := context.Background()
	created := workloadRisk(podRisk(podA, 0.9))
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, created), created)

	// 旧 Pod 已被替换：本轮只有健康的新 Pod（领头、风险 0）
	healthy := &aiops.SubjectRisk{SubjectKey: apiSubject, Lead: podRisk(podB, 0)}
	s.RecordActivity(ctx, "inc-1", podA, healthy, transitionEpoch.Add(10*time.Minute))
	if detail := loadDetail(t, s); detail.RootCause != podA {
		t.Fatalf("健康的新 Pod 不取代源头，实际 %s", detail.RootCause)
	}

	// 新 Pod 有了风险、成了本轮领头：仍按状态机给的源头写角色
	risky := workloadRisk(podRisk(podB, 0.6))
	s.RecordActivity(ctx, "inc-1", podA, risky, transitionEpoch.Add(20*time.Minute))
	detail := loadDetail(t, s)
	if detail.RootCause != podA {
		t.Errorf("源头不换，实际 %s", detail.RootCause)
	}
	want := map[string]string{podA: "root_cause", podB: "affected"}
	if got := rolesByEntity(detail); !reflect.DeepEqual(got, want) {
		t.Errorf("成员角色 = %v, want %v", got, want)
	}
}

// 状态变化写成员角色时按变化里的源头（不按本轮的领头）
func TestApplyTransition_RolesFollowTransitionSource(t *testing.T) {
	s, _ := openSQLiteStore(t)
	ctx := context.Background()
	created := workloadRisk(podRisk(podA, 0.6))
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, created), created)

	recurred := workloadRisk(podRisk(podB, 0.7), podRisk(podA, 0.3))
	s.ApplyTransition(ctx, change(aiops.TransitionRecurred, transitionEpoch.Add(time.Hour), recurred, func(tr *aiops.IncidentTransition) {
		tr.RootCause = podA
	}), recurred)

	detail := loadDetail(t, s)
	want := map[string]string{podA: "root_cause", podB: "affected"}
	if got := rolesByEntity(detail); !reflect.DeepEqual(got, want) {
		t.Errorf("成员角色 = %v, want %v", got, want)
	}
	if detail.RootCause != podA {
		t.Errorf("根因 = %s, want %s", detail.RootCause, podA)
	}
}

func TestSource(t *testing.T) {
	t0 := transitionEpoch
	cases := []struct {
		name  string
		root  string
		onset map[string]time.Time
		want  string
	}{
		{"根因最早", podA, map[string]time.Time{podA: t0, podB: t0.Add(time.Hour)}, podA},
		{"同样早时根因优先", podB, map[string]time.Time{podA: t0, podB: t0}, podB},
		{"有成员比根因早", podB, map[string]time.Time{podA: t0, podB: t0.Add(3 * time.Hour)}, podA},
		{"根因没有证据", podC, map[string]time.Time{podB: t0.Add(time.Minute), podA: t0.Add(time.Minute)}, podA},
		{"谁都没有证据", podC, map[string]time.Time{}, podC},
	}
	for _, c := range cases {
		if got := Source(c.root, c.onset); got != c.want {
			t.Errorf("%s: Source = %s, want %s", c.name, got, c.want)
		}
	}
}

// 改版前写下的事件：库里的根因是后来才出问题的 Pod（滚动出来的新 Pod）。成员卡的「源头」按证据最早的那个标
func TestGetIncident_LeadIsEarliestSource(t *testing.T) {
	s, _ := openSQLiteStore(t)
	ctx := context.Background()
	created := workloadRisk(crashingPod(podA, 0.9))
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, created), created)
	later := workloadRisk(crashingPod(podB, 0.6))
	// 旧做法把根因跟到了本轮领头 podB
	s.ApplyTransition(ctx, change(aiops.TransitionRecurred, transitionEpoch.Add(3*time.Hour), later), later)

	detail := loadDetail(t, s)
	if detail.RootCause != podB {
		t.Fatalf("前置条件：库里的根因是 podB，实际 %s", detail.RootCause)
	}
	leads := map[string]bool{}
	for _, m := range detail.Members {
		leads[m.EntityKey] = m.IsLead
	}
	if !leads[podA] || leads[podB] {
		t.Errorf("源头应标在最早出问题的 podA 上: %+v", leads)
	}
}
