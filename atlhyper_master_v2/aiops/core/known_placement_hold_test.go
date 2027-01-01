package core

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

const (
	idleK8sKey    = "data/service/db"      // K8s Service data/db 不并时的实体键
	idleTracedKey = "shop/service/db@prod" // 链路服务 shop/db（prod）的实体键
)

var idleStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// idleDBSnap 链路里的服务 svcNs/db（环境 prod）跑在 K8s 命名空间 data（StatefulSet db、K8s Service data/db 选中它的 Pod，Pod 正常），
// 这会儿闲着：服务清单里没有它、没有工作负载对应，只剩主控记下的见过的服务环境那一行，行里的 K8s 命名空间是 k8sNs
// （空串：旧版 Agent 没报；也就是改之前的认法——不读这一列）。另有一个不相干的、一直在崩溃的 Pod ops/worker-0
// （一轮里一个有风险的实体都没有时引擎不评估，见 handleGoneSubjects），它的事件不看
func idleDBSnap(at time.Time, svcNs, k8sNs string) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{
		ClusterID:    mergeCluster,
		FetchedAt:    at,
		Nodes:        []cluster.Node{{Summary: cluster.NodeSummary{Name: "node-a"}}},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "data", Name: "db"}}},
		Pods: []cluster.Pod{{
			Summary:    cluster.PodSummary{Namespace: "data", Name: "db-0", OwnerKind: "StatefulSet", OwnerName: "db", NodeName: "node-a"},
			Labels:     map[string]string{"app": "db"},
			Containers: []cluster.PodContainerDetail{{Name: "db", State: "running", Ready: true}},
		}, {
			Summary:    cluster.PodSummary{Namespace: "ops", Name: "worker-0", NodeName: "node-a"},
			Containers: []cluster.PodContainerDetail{{Name: "worker", State: "waiting", StateReason: "CrashLoopBackOff"}},
		}},
		Services: []cluster.Service{{Summary: cluster.ServiceSummary{Namespace: "data", Name: "db"}, Selector: map[string]string{"app": "db"}}},
		OTel: &cluster.OTelSnapshot{KnownServiceEnvs: []apm.KnownServiceEnv{
			{Namespace: svcNs, Name: "db", Environment: "prod", K8sNamespace: k8sNs, LastSeen: at.Add(-time.Hour)},
		}},
	}
}

// transitionView 一次事件变化里比得上的部分（事件号随机，不比）；分钟从上线那一刻算
type transitionView struct {
	Minute   int
	Kind     aiops.TransitionKind
	Subject  string
	From, To aiops.EntityState
	Gone     bool
}

func (v transitionView) String() string {
	return fmt.Sprintf("%d分 %s %s %s→%s gone=%v", v.Minute, v.Kind, v.Subject, v.From, v.To, v.Gone)
}

// driveSubject 上线前：直接按主体喂风险（每轮一分钟），把事件推到 state（警告 / 事件中 / 恢复观察）
func driveSubject(t *testing.T, m *mergeEngine, subject string, state aiops.EntityState) {
	t.Helper()
	risk := func(r float64) map[string]*aiops.SubjectRisk {
		lead := &aiops.EntityRisk{EntityKey: subject, EntityType: "service", RLocal: r, RFinal: r}
		return map[string]*aiops.SubjectRisk{subject: {SubjectKey: subject, RFinal: r, Lead: lead, Members: []*aiops.EntityRisk{lead}}}
	}
	step := func(r float64, n int) {
		for range n {
			m.sm.EvaluateWithAbsence(context.Background(), mergeCluster, risk(r), nil)
			m.clock = m.clock.Add(time.Minute)
		}
	}
	switch state {
	case aiops.StateWarning:
		step(0.3, 4)
	case aiops.StateIncident:
		step(0.6, 9)
	case aiops.StateRecovery:
		step(0.3, 4)
		step(0.05, 7)
	}
	if got := m.sm.GetEntry(mergeCluster, subject); got == nil || got.CurrentState != state {
		t.Fatalf("上线前应在 %s：%+v", state, got)
	}
}

// deployWithInFlight 上线前在 subject 上有一起没结束的事件（state），主控重启接手（同一个库、新的引擎与状态机，从库里恢复），
// 之后 rounds 轮都是闲着的快照。返回重启后的引擎、那起事件的号与上线后的事件变化
func deployWithInFlight(t *testing.T, subject string, state aiops.EntityState, svcNs, k8sNs string, rounds int) (*mergeEngine, string, []transitionView) {
	t.Helper()
	repo := openIncidentRepo(t)
	before := newMergeEngineOn(t, repo)
	before.clock = idleStart
	before.engine.now = func() time.Time { return before.clock }
	driveSubject(t, before, subject, state)
	id := before.sm.OpenIncidentOf(mergeCluster, subject)

	after := newMergeEngineOn(t, repo)
	after.clock = before.clock
	after.engine.now = func() time.Time { return after.clock }
	deployedAt := after.clock
	if err := after.reloadActiveIncidents(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := after.sm.OpenIncidentOf(mergeCluster, subject); got != id {
		t.Fatalf("重启后应从库里恢复那起事件：%q，want %q", got, id)
	}
	var views []transitionView
	after.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		if strings.HasPrefix(tr.SubjectKey, "ops/") {
			return
		}
		views = append(views, transitionView{int(tr.At.Sub(deployedAt) / time.Minute), tr.Kind, tr.SubjectKey, tr.FromState, tr.ToState, tr.SubjectGone})
	})
	for range rounds {
		after.round(t, idleDBSnap(after.clock, svcNs, k8sNs))
	}
	sort.Slice(views, func(i, j int) bool { return views[i].String() < views[j].String() })
	return after, id, views
}

// 上线时 K8s Service 自己的键上有没结束的事件（警告 / 事件中 / 恢复观察）、服务闲着、服务命名空间 ≠ K8s 命名空间：
// 重启接手之后不因为并实体被当成对象已删除、链路服务的键上不另开一起、不升级，事件主体不变——事件变化与改之前一字不差
func TestKnownPlacementHold_InFlightOnK8sServiceKey(t *testing.T) {
	for _, state := range []aiops.EntityState{aiops.StateWarning, aiops.StateIncident, aiops.StateRecovery} {
		t.Run(string(state), func(t *testing.T) {
			m, id, got := deployWithInFlight(t, idleK8sKey, state, "shop", "data", 15)
			_, _, want := deployWithInFlight(t, idleK8sKey, state, "shop", "", 15)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("上线后的事件变化与改之前不同：\n got  %v\n want %v", got, want)
			}
			for _, v := range got {
				if v.Gone || v.Subject != idleK8sKey || v.Kind == aiops.TransitionCreated || v.Kind == aiops.TransitionEscalated {
					t.Errorf("不应有：%v", v)
				}
			}
			if cur := m.sm.OpenIncidentOf(mergeCluster, idleK8sKey); cur != id {
				t.Errorf("那起事件应接着走：%q，want %q", cur, id)
			}
			if keys := m.riskKeys(); !containsString(keys, idleK8sKey) || containsString(keys, idleTracedKey) {
				t.Errorf("事件没结束时照改之前那样不并：%v", keys)
			}
		})
	}
}

// 那起事件结束之后照新的规则并：K8s Service 的实体并到链路服务上
func TestKnownPlacementHold_MergesAfterIncidentEnds(t *testing.T) {
	m, id, _ := deployWithInFlight(t, idleK8sKey, aiops.StateRecovery, "shop", "data", 3)
	m.clock = m.clock.Add(7 * time.Hour) // 没升级过的观察期 6 小时（关闭由主控的定时检查做）
	m.sm.CheckRecoveryToStable(context.Background())
	if cur := m.sm.OpenIncidentOf(mergeCluster, idleK8sKey); cur != "" {
		t.Fatalf("观察期满应关闭：%q（%s）", cur, id)
	}
	m.round(t, idleDBSnap(m.clock, "shop", "data"))
	if keys := m.riskKeys(); containsString(keys, idleK8sKey) || !containsString(keys, idleTracedKey) {
		t.Errorf("事件结束后并到链路服务上：%v", keys)
	}
}

// 上线时链路服务自己的键上有没结束的事件（有请求时开的）、服务闲着：改之前 K8s Service 闲着时不并，链路服务的键这一轮没有实体，
// 被当成对象已删除进恢复观察；改之后 K8s Service 并过来，主体还在，按平常的规则走（这一处行为变了，是这次要改的）
func TestKnownPlacementHold_InFlightOnTracedKeyNoLongerGone(t *testing.T) {
	m, id, got := deployWithInFlight(t, idleTracedKey, aiops.StateWarning, "shop", "data", 15)
	_, _, before := deployWithInFlight(t, idleTracedKey, aiops.StateWarning, "shop", "", 15)
	goneBefore := false
	for _, v := range before {
		goneBefore = goneBefore || v.Gone
	}
	if !goneBefore {
		t.Fatalf("对照：改之前应按对象已删除处理：%v", before)
	}
	for _, v := range got {
		if v.Gone || v.Subject != idleTracedKey || v.Kind == aiops.TransitionCreated || v.Kind == aiops.TransitionEscalated {
			t.Errorf("不应有：%v", v)
		}
	}
	if len(got) != 1 || got[0].Kind != aiops.TransitionRecoveryStarted || got[0].Minute != int(warningClearedHoldMinutes) {
		t.Errorf("按平常的规则在风险回落满 %d 分钟后进恢复观察：%v", warningClearedHoldMinutes, got)
	}
	if cur := m.sm.OpenIncidentOf(mergeCluster, idleTracedKey); cur != id {
		t.Errorf("事件号不变：%q，want %q", cur, id)
	}
}

// warningClearedHoldMinutes 状态机警告 → 恢复观察的保持时长（分钟）
const warningClearedHoldMinutes = 5

// 阳性对照：服务命名空间 = K8s 命名空间（服务 data/db）：读不读记下的 K8s 命名空间，上线后的事件变化与实体都一样
func TestKnownPlacementHold_SameNamespaceUnchanged(t *testing.T) {
	const subject = "data/service/db@prod"
	for _, state := range []aiops.EntityState{aiops.StateWarning, aiops.StateRecovery} {
		t.Run(string(state), func(t *testing.T) {
			m, _, got := deployWithInFlight(t, subject, state, "data", "data", 10)
			c, _, want := deployWithInFlight(t, subject, state, "data", "", 10)
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("事件变化：\n got  %v\n want %v", got, want)
			}
			if fmt.Sprint(m.riskKeys()) != fmt.Sprint(c.riskKeys()) || !containsString(m.riskKeys(), subject) {
				t.Errorf("实体：%v，want %v", m.riskKeys(), c.riskKeys())
			}
		})
	}
}

// holdKnownPlacementMerges：只动「只因读了记下的落点才变」的合并，且只在那个 K8s Service 原来的键有没结束的事件时
func TestHoldKnownPlacementMerges_OnlyChangedWithOpenIncident(t *testing.T) {
	snap := idleDBSnap(idleStart, "shop", "data")
	names := aiops.ServiceEntityNames(serviceresolve.Of(snap).TracedServiceNames())
	if names["data/db"] != (serviceresolve.TracedIdentity{Namespace: "shop", Name: "db", Env: "prod"}) {
		t.Fatalf("前提：读了记下的落点就并：%v", names)
	}
	if got := holdKnownPlacementMerges(mergeCluster, snap, names, fakeOpen{}); len(got) != 1 {
		t.Errorf("没有没结束的事件：照新的并：%v", got)
	}
	if got := holdKnownPlacementMerges(mergeCluster, snap, names, fakeOpen{"c1|" + idleTracedKey: "inc-1"}); len(got) != 1 {
		t.Errorf("链路服务的键上有事件：照新的并：%v", got)
	}
	if got := holdKnownPlacementMerges(mergeCluster, snap, names, fakeOpen{"c1|" + idleK8sKey: "inc-1"}); len(got) != 0 {
		t.Errorf("K8s Service 原来的键上有事件：这一轮不并：%v", got)
	}
	if len(names) != 1 {
		t.Errorf("不改传进来的那一份：%v", names)
	}
	// 不读记下的落点时本来就有的合并（工作负载对应认出的）不动
	snap.OTel.ServiceWorkloads = []apm.ServiceWorkload{{Namespace: "shop", Service: "db", Environment: "prod", K8sNamespace: "data", Workload: "db", LastSeen: idleStart}}
	snap.Deployments = []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "data", Name: "db"}}}
	names = aiops.ServiceEntityNames(serviceresolve.Of(snap).TracedServiceNames())
	if got := holdKnownPlacementMerges(mergeCluster, snap, names, fakeOpen{"c1|" + idleK8sKey: "inc-1"}); fmt.Sprint(got) != fmt.Sprint(names) {
		t.Errorf("本来就有的合并不动：%v，want %v", got, names)
	}
}
