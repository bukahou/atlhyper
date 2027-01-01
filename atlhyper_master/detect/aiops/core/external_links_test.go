package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/aiops/statemachine"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

const (
	linkCluster   = "c1"
	gwSubject     = "shop/deployment/gateway"
	gwPod         = "shop/pod/gateway-7d-a"
	entrySubject  = "shop/ingress/gateway" // 自带检测「从外面打不开」的主体：域名背后第一个服务的入口实体
	externalHost  = "_cluster/external/shop.example.com"
	gwIncidentID  = "inc-gw"
	entryIncident = "inc-entry"
)

var linkT0 = time.Date(2026, 1, 1, 12, 40, 0, 0, time.UTC)

// linkEngine 事件存储（真实 SQLite）+ 状态机 + 依赖图：入口 → 转发到 → 服务 → 选中 → 网关的 Pod；另有一个不在任何边上的域名实体之外的对象
func linkEngine(t *testing.T, repo database.AIOpsIncidentRepository) *engine {
	t.Helper()
	e := &engine{incidentStore: incident.NewStore(repo), corr: correlator.NewCorrelator(), bgCtx: context.Background()}
	e.sm = statemachine.NewStateMachine(smTransitions{e}, incident.NewIncidentID)
	g := aiops.NewDependencyGraph(linkCluster)
	g.AddNode(entrySubject, "ingress", "shop", "gateway", nil)
	g.AddNode("shop/service/gateway", "service", "shop", "gateway", nil)
	g.AddNode(gwPod, "pod", "shop", "gateway-7d-a", nil)
	g.AddEdge(entrySubject, "shop/service/gateway", "routes_to", 1)
	g.AddEdge("shop/service/gateway", gwPod, "selects", 1)
	g.RebuildIndex()
	e.corr.Update(linkCluster, g)
	return e
}

var linkSubjects = map[string]string{gwPod: gwSubject}

// openGateway 状态机开的网关那一起（只到警告），开始于 at
func openGateway(e *engine, at time.Time) {
	risk := &aiops.SubjectRisk{SubjectKey: gwSubject, RFinal: 0.4, Lead: podRisk(gwPod, 0.4), Members: []*aiops.EntityRisk{podRisk(gwPod, 0.4)}}
	e.OnTransition(e.bgCtx, aiops.IncidentTransition{
		Kind: aiops.TransitionCreated, IncidentID: gwIncidentID, ClusterID: linkCluster, SubjectKey: gwSubject, RootCause: gwPod,
		FromState: aiops.StateHealthy, ToState: aiops.StateWarning, Severity: "medium", RFinal: 0.4, PeakRisk: 0.4,
		EpisodeStartedAt: at, At: at,
	}, risk)
	e.sm.RestoreEntry(&aiops.StateMachineEntry{
		ClusterID: linkCluster, SubjectKey: gwSubject, CurrentState: aiops.StateWarning, IncidentID: gwIncidentID,
		EpisodeStartedAt: at.Unix(), LastRFinal: 0.4, RootCause: gwPod,
	})
}

// detectorChange 自带检测开的事件的一次变化（与条件模块发出的同形：开立后紧接着升级）
func detectorChange(kind aiops.TransitionKind, id, subject string, startedAt, at time.Time) aiops.IncidentTransition {
	from, to := aiops.StateHealthy, aiops.StateWarning
	switch kind {
	case aiops.TransitionEscalated:
		from, to = aiops.StateWarning, aiops.StateIncident
	case aiops.TransitionRecoveryStarted:
		from, to = aiops.StateIncident, aiops.StateRecovery
	}
	return aiops.IncidentTransition{
		Kind: kind, IncidentID: id, ClusterID: linkCluster, SubjectKey: subject, RootCause: subject,
		FromState: from, ToState: to, Severity: "high", RFinal: 0.7, PeakRisk: 0.7, ReachedIncident: kind != aiops.TransitionCreated,
		Detector:         &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "shop.example.com", Value: 3},
		EpisodeStartedAt: startedAt, At: at,
	}
}

// openDetector 自带检测开一起：开立 + 升级
func openDetector(e *engine, id, subject string, startedAt time.Time) {
	risk := &aiops.SubjectRisk{SubjectKey: subject, RFinal: 0.7, Lead: &aiops.EntityRisk{EntityKey: subject, EntityType: "ingress", RFinal: 0.7}}
	risk.Members = []*aiops.EntityRisk{risk.Lead}
	e.RecordExternalTransition(e.bgCtx, detectorChange(aiops.TransitionCreated, id, subject, startedAt, startedAt), risk)
	e.RecordExternalTransition(e.bgCtx, detectorChange(aiops.TransitionEscalated, id, subject, startedAt, startedAt), risk)
}

// 网关只到警告时入口（自带检测开的）开立：下一轮归并把它挂到网关那起下面，并发出一条关联变化；它不另外自动调查的判断（LinkedRoot）读得到
func TestLink_DetectorIncidentUnderWorkloadRoot(t *testing.T) {
	e := linkEngine(t, openIncidentRepo(t))
	var published []aiops.IncidentLink
	e.SubscribeLinks(func(l aiops.IncidentLink) { published = append(published, l) })
	openGateway(e, linkT0)
	openDetector(e, entryIncident, entrySubject, linkT0.Add(53*time.Second))

	e.updateLinks(linkCluster, linkSubjects, linkT0.Add(time.Minute))

	if len(published) != 1 || published[0].IncidentID != entryIncident || published[0].RootIncidentID != gwIncidentID ||
		published[0].Subject != entrySubject {
		t.Fatalf("应发出一条「入口归到网关下」的关联: %+v", published)
	}
	if got := e.LinkedRoot(entryIncident); got != gwIncidentID {
		t.Errorf("LinkedRoot(入口) = %q", got)
	}
	if got := e.LinkedRoot(gwIncidentID); got != "" {
		t.Errorf("网关是源头，不归在谁下面: %q", got)
	}
	links := e.incidentStore.ActiveLinksWithSubjects(e.bgCtx)
	if len(links) != 1 || links[0].IncidentID != entryIncident || len(links[0].Path) != 3 {
		t.Errorf("关联应落库（含路径 入口 → 服务 → Pod）: %+v", links)
	}
}

// 对照：没有引擎外的候选时（旧行为）入口那起不挂；它比网关早开始超过 StartSkew 时也不挂
func TestLink_DetectorIncidentControls(t *testing.T) {
	t.Run("网关比它晚开始超过时间差", func(t *testing.T) {
		e := linkEngine(t, openIncidentRepo(t))
		openGateway(e, linkT0.Add(3*time.Minute))
		openDetector(e, entryIncident, entrySubject, linkT0)
		e.updateLinks(linkCluster, linkSubjects, linkT0.Add(4*time.Minute))
		if got := e.LinkedRoot(entryIncident); got != "" {
			t.Errorf("源头晚开始超过时间差时不挂: %q", got)
		}
	})
	t.Run("主体不在依赖图里", func(t *testing.T) {
		e := linkEngine(t, openIncidentRepo(t))
		openGateway(e, linkT0)
		openDetector(e, entryIncident, externalHost, linkT0.Add(30*time.Second))
		e.updateLinks(linkCluster, linkSubjects, linkT0.Add(time.Minute))
		if got := e.LinkedRoot(entryIncident); got != "" {
			t.Errorf("主体不在依赖图里的不参与: %q", got)
		}
	})
	t.Run("并进别的事件的那一种不是候选", func(t *testing.T) {
		e := linkEngine(t, openIncidentRepo(t))
		openGateway(e, linkT0)
		matched := detectorChange(aiops.TransitionConditionMatched, gwIncidentID, gwSubject, linkT0, linkT0.Add(time.Second))
		matched.FromState, matched.ToState = "", ""
		e.RecordExternalTransition(e.bgCtx, matched, nil)
		if got := e.external.list(linkCluster); len(got) != 0 {
			t.Errorf("condition_matched 的事件号是别的事件的，不应记成候选: %+v", got)
		}
	})
}

// 它永远不当源头：网关那起反而更晚、依赖可达到入口也不会挂到入口下（入口是现象，不是原因）
func TestLink_DetectorIncidentNeverRoot(t *testing.T) {
	e := linkEngine(t, openIncidentRepo(t))
	g := e.corr.GetGraph(linkCluster)
	g.AddEdge("shop/service/gateway", entrySubject, "calls", 1) // 人为加一条反向的边：网关的成员依赖可达到入口
	g.RebuildIndex()
	openDetector(e, entryIncident, entrySubject, linkT0)
	openGateway(e, linkT0.Add(time.Minute))
	e.updateLinks(linkCluster, map[string]string{gwPod: gwSubject, "shop/service/gateway": gwSubject}, linkT0.Add(2*time.Minute))
	if got := e.LinkedRoot(gwIncidentID); got != "" {
		t.Errorf("检测开的事件不当源头: 网关被挂到 %q 下", got)
	}
}

// 入口那起进入恢复观察：不再是候选，关联解除（与状态机的事件同一个口径）
func TestLink_DetectorIncidentRecoveryUnlinks(t *testing.T) {
	e := linkEngine(t, openIncidentRepo(t))
	var published []aiops.IncidentLink
	e.SubscribeLinks(func(l aiops.IncidentLink) { published = append(published, l) })
	openGateway(e, linkT0)
	openDetector(e, entryIncident, entrySubject, linkT0.Add(53*time.Second))
	e.updateLinks(linkCluster, linkSubjects, linkT0.Add(time.Minute))

	e.RecordExternalTransition(e.bgCtx, detectorChange(aiops.TransitionRecoveryStarted, entryIncident, entrySubject, linkT0.Add(53*time.Second), linkT0.Add(3*time.Minute)), nil)
	e.updateLinks(linkCluster, linkSubjects, linkT0.Add(3*time.Minute+10*time.Second))
	if len(published) != 2 || published[1].IncidentID != entryIncident || published[1].RootIncidentID != "" {
		t.Errorf("进入恢复观察后应解除: %+v", published)
	}
}

// 主控重启：关联从库里恢复，检测开的事件的候选也从库里读回 —— 下一轮归并照样成立、不先解除再挂
func TestLink_DetectorCandidateRestoredAfterRestart(t *testing.T) {
	repo := openIncidentRepo(t)
	before := linkEngine(t, repo)
	openGateway(before, linkT0)
	openDetector(before, entryIncident, entrySubject, linkT0.Add(53*time.Second))
	before.updateLinks(linkCluster, linkSubjects, linkT0.Add(time.Minute))
	if before.LinkedRoot(entryIncident) != gwIncidentID {
		t.Fatal("前提：重启前已挂上")
	}

	after := linkEngine(t, repo)
	var published []aiops.IncidentLink
	after.SubscribeLinks(func(l aiops.IncidentLink) { published = append(published, l) })
	after.reloadActiveIncidents(context.Background())
	after.reloadLinks()
	if got := after.external.list(linkCluster); len(got) != 1 || got[0].incidentID != entryIncident ||
		!got[0].startedAt.Equal(linkT0.Add(53*time.Second)) || got[0].subjectKey != entrySubject {
		t.Fatalf("检测开的事件应从库里读回成候选（开始时刻取这一轮异常的起点）: %+v", got)
	}
	if after.sm.GetEntry(linkCluster, entrySubject) != nil {
		t.Error("检测开的事件仍不交给状态机")
	}
	published = nil
	after.updateLinks(linkCluster, linkSubjects, linkT0.Add(2*time.Minute))
	if len(published) != 0 {
		t.Errorf("重启后的第一轮归并不应有变化（不先解除再挂）: %+v", published)
	}
	if got := after.LinkedRoot(entryIncident); got != gwIncidentID {
		t.Errorf("重启后 LinkedRoot(入口) = %q", got)
	}
}
