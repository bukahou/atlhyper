package actions

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

// addDeployment 快照里另放一个 Deployment（照 data/db 的样子，换命名空间与名字）
func (h *harness) addDeployment(namespace, name string) {
	h.snaps.mu.Lock()
	defer h.snaps.mu.Unlock()
	d := h.snaps.snap.Deployments[0]
	d.Summary.Namespace, d.Summary.Name, d.Summary.UID = namespace, name, ""
	h.snaps.snap.Deployments = append(h.snaps.snap.Deployments, d)
	withUIDs(h.snaps.snap)
}

// anywhere 3 档，白名单里命名空间留空（= 所有命名空间）
func anywhere() PlanPolicy {
	return PlanPolicy{Propose: true, AutoExecute: true, MaxAutoPerReport: 1, Allowlist: []model.AutonomyRule{
		{Change: model.ChangeScale, TargetKinds: []string{"Deployment"}, Namespaces: []string{}},
		{Change: model.ChangeRestart, TargetKinds: []string{"Deployment"}, Namespaces: []string{}},
	}}
}

func evidenceFor(entityKey string) string {
	return `{"summary":"s","rootCause":{"statement":"r"},"confirmed":[{"statement":"x","basis":"y","entityKey":"` + entityKey + `","key":"k"}],"ruledOut":[],"open":[],"confidence":0.95}`
}

func changeOf(kind, namespace, name string, replicas *int32) *model.PlanChange {
	return &model.PlanChange{Kind: kind, Target: model.PlanTarget{Kind: "Deployment", Namespace: namespace, Name: name}, Replicas: replicas}
}

// 报告写得再像真的（把握 0.95、有一条证实了的判断说的就是它），系统命名空间的、调到 0 的、与这起事件无关的都不自己执行，留给人批准
func TestAutoGuard_HeldForHuman(t *testing.T) {
	zero, three := int32(0), int32(3)
	for _, tc := range []struct {
		name   string
		change *model.PlanChange
		key    string
		want   string
	}{
		{"系统命名空间", changeOf(model.ChangeRestart, "kube-system", "coredns", nil), "kube-system/deployment/coredns", "system_namespace"},
		{"K8s 保留的 kube- 前缀", changeOf(model.ChangeRestart, "kube-flannel", "flannel", nil), "kube-flannel/deployment/flannel", "system_namespace"},
		{"AtlHyper 自己", changeOf(model.ChangeRestart, "atlhyper-dev", "atlhyper-controller", nil), "atlhyper-dev/deployment/atlhyper-controller", "system_namespace"},
		{"调到 0", changeOf(model.ChangeScale, "data", "db", &zero), "data/deployment/db", "scale_to_zero"},
		{"与事件无关", changeOf(model.ChangeScale, "shop", "billing", &three), "shop/deployment/billing", "unrelated_target"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			if tc.change.Target.Name != "db" {
				h.addDeployment(tc.change.Target.Namespace, tc.change.Target.Name)
			}
			tl := h.withTimeline()
			reports := h.autoReady(anywhere())
			reports.findings[7] = evidenceFor(tc.key)
			if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, []model.InvestigationProposal{{Title: "a", Change: tc.change}}); err != nil {
				t.Fatal(err)
			}
			h.svc.wg.Wait()
			list, err := plansIn(h.svc, context.Background(), "c1", "inc-1")
			if err != nil || len(list) != 1 {
				t.Fatalf("应建一条：%v %v", list, err)
			}
			if len(h.cmds.reqs) != 0 || list[0].Status != model.PlanProposed {
				t.Fatalf("不自己执行、留在待批准：下发 %d 条，%s", len(h.cmds.reqs), list[0].Status)
			}
			if got := heldReasons(t, tl); !slices.Equal(got, []string{tc.key + "/" + tc.want}) {
				t.Errorf("时间线说得出是哪一道拦的：%v，期望 %s", got, tc.want)
			}
			if len(h.audit.logs) != 1 || h.audit.logs[0].Success || h.audit.logs[0].StatusCode != 409 || h.audit.logs[0].ErrorMessage != tc.want {
				t.Errorf("审计记 409 与原因：%+v", h.audit.logs[0])
			}
			// 人批准照旧：同一份方案批准后照常下发
			if got := h.approveAndWait(t, list[0].ID); got.Status != model.PlanWatching || len(h.cmds.reqs) != 1 {
				t.Errorf("人批准不受影响：%s，下发 %d 条", got.Status, len(h.cmds.reqs))
			}
		})
	}
}

// fakeIncidentRecords 后端自己记下的事件、成员、被连带的对象、归并与同组，加依赖图
type fakeIncidentRecords struct {
	incidents map[string]*database.AIOpsIncident
	members   map[string][]string
	impacts   []string
	links     []*database.AIOpsIncidentLink
	graph     *aiops.DependencyGraph
	err       error
}

func (f *fakeIncidentRecords) GetByID(_ context.Context, id string) (*database.AIOpsIncident, error) {
	return f.incidents[id], f.err
}

func (f *fakeIncidentRecords) GetEntities(_ context.Context, id string) ([]*database.AIOpsIncidentEntity, error) {
	var out []*database.AIOpsIncidentEntity
	for _, k := range f.members[id] {
		out = append(out, &database.AIOpsIncidentEntity{IncidentID: id, EntityKey: k})
	}
	return out, nil
}

func (f *fakeIncidentRecords) ListImpacts(_ context.Context, id string) ([]*database.AIOpsIncidentImpact, error) {
	var out []*database.AIOpsIncidentImpact
	for _, k := range f.impacts {
		out = append(out, &database.AIOpsIncidentImpact{IncidentID: id, EntityKey: k})
	}
	return out, nil
}

func (f *fakeIncidentRecords) ListCoGroup(_ context.Context, group string) ([]*database.AIOpsIncident, error) {
	var out []*database.AIOpsIncident
	for _, inc := range f.incidents {
		if inc.CoGroupID == group {
			out = append(out, inc)
		}
	}
	return out, nil
}

func (f *fakeIncidentRecords) ListActiveLinks(context.Context, string) ([]*database.AIOpsIncidentLink, error) {
	return f.links, nil
}

func (f *fakeIncidentRecords) GetGraph(string) *aiops.DependencyGraph { return f.graph }

func graphOf(edges ...[3]string) *aiops.DependencyGraph {
	g := aiops.NewDependencyGraph("c1")
	for _, e := range edges {
		g.AddEdge(e[0], e[1], e[2], 1)
	}
	g.RebuildIndex()
	return g
}

// 后端自己记着有关系的照常自己执行：被连带的对象、归并与同组的那几起、依赖链上的（从选中成员 Pod 的服务沿调用走到它的 Pod）。
// 方案改的都是 shop/billing，事件的主体是 data/db；最后几行是对照：同样的图反着走、走得太远、解除不了的关系都不算
func TestAutoGuard_RelatedByRecords(t *testing.T) {
	const billing = "shop/deployment/billing"
	calls := func(from, to string) [3]string { return [3]string{from, to, "calls"} }
	selects := func(svc, pod string) [3]string { return [3]string{svc, pod, "selects"} }
	db, pod := "data/service/db", "shop/pod/billing-1"
	for _, tc := range []struct {
		name  string
		setup func(r *fakeIncidentRecords)
		runs  bool
	}{
		{"主体", func(r *fakeIncidentRecords) { r.incidents["inc-1"].Subject = billing }, true},
		{"成员是它的 Pod", func(r *fakeIncidentRecords) { r.members["inc-1"] = []string{pod} }, true},
		{"被连带的服务落在它身上", func(r *fakeIncidentRecords) { r.impacts = []string{"shop/service/billing"} }, true},
		{"归到的源头是它", func(r *fakeIncidentRecords) {
			r.incidents["inc-2"] = &database.AIOpsIncident{ID: "inc-2", Subject: billing}
			r.links = []*database.AIOpsIncidentLink{{IncidentID: "inc-1", RootIncidentID: "inc-2"}}
		}, true},
		{"归到这起下面的是它", func(r *fakeIncidentRecords) {
			r.incidents["inc-2"] = &database.AIOpsIncident{ID: "inc-2", Subject: billing}
			r.links = []*database.AIOpsIncidentLink{{IncidentID: "inc-2", RootIncidentID: "inc-1"}}
		}, true},
		{"同一组的", func(r *fakeIncidentRecords) {
			r.incidents["inc-1"].CoGroupID = "inc-1"
			r.incidents["inc-2"] = &database.AIOpsIncident{ID: "inc-2", Subject: billing, CoGroupID: "inc-1"}
		}, true},
		{"依赖链上", func(r *fakeIncidentRecords) {
			r.graph = graphOf(selects(db, "data/pod/db-1"), calls(db, "shop/service/billing-api"), selects("shop/service/billing-api", pod))
		}, true},
		{"对照：它依赖出事的，不是出事的依赖它", func(r *fakeIncidentRecords) {
			r.graph = graphOf(selects(db, "data/pod/db-1"), calls("shop/service/billing", db), selects("shop/service/billing", pod))
		}, false},
		{"对照：隔得太远", func(r *fakeIncidentRecords) {
			r.graph = graphOf(selects(db, "data/pod/db-1"), calls(db, "a/service/a"), calls("a/service/a", "a/service/b"), calls("a/service/b", "a/service/c"),
				calls("a/service/c", "shop/service/billing-api"), selects("shop/service/billing-api", pod))
		}, false},
		{"对照：别的两起之间的归并", func(r *fakeIncidentRecords) {
			r.incidents["inc-2"] = &database.AIOpsIncident{ID: "inc-2", Subject: billing}
			r.links = []*database.AIOpsIncidentLink{{IncidentID: "inc-2", RootIncidentID: "inc-3"}}
		}, false},
		{"对照：事件已经不在了", func(r *fakeIncidentRecords) { r.incidents = nil }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.addDeployment("shop", "billing")
			h.addPod("data", "db-1", "ReplicaSet", "db-rs")
			h.addPod("shop", "billing-1", "ReplicaSet", "billing-rs")
			h.snaps.snap.ReplicaSets = []cluster.ReplicaSet{replicaSetOf("data", "db-rs", "db"), replicaSetOf("shop", "billing-rs", "billing")}
			reports := h.autoReady(anywhere())
			reports.findings[7] = evidenceFor("shop/deployment/billing")
			tl := h.withTimeline()
			tc.setup(h.records)
			if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7,
				[]model.InvestigationProposal{{Title: "a", Change: changeOf(model.ChangeRestart, "shop", "billing", nil)}}); err != nil {
				t.Fatal(err)
			}
			h.svc.wg.Wait()
			if got := len(h.cmds.reqs) == 1; got != tc.runs {
				t.Errorf("自己执行 = %v，期望 %v；时间线 %v", got, tc.runs, heldReasons(t, tl))
			}
		})
	}
}

// 方案挂在对象自己的那起事件上时，看的仍是调查的那起：对象自己有事件，不等于与查的这起有关
func TestAutoGuard_ByInvestigatedIncident(t *testing.T) {
	h := newHarness(t)
	h.addDeployment("shop", "billing")
	reports := h.autoReady(anywhere())
	reports.findings[7] = evidenceFor("shop/deployment/billing")
	own := &database.AIOpsIncident{ID: "inc-9", ClusterID: "c1", State: "incident", Subject: "shop/deployment/billing"}
	h.records.incidents["inc-9"] = own
	h.svc.SetIncidentRouting(IncidentRouting{Reports: reports, Entities: entityIncidents{own}})
	tl := h.withTimeline()
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7,
		[]model.InvestigationProposal{{Title: "a", Change: changeOf(model.ChangeRestart, "shop", "billing", nil)}}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	if got := heldReasons(t, tl); len(h.cmds.reqs) != 0 || !slices.Equal(got, []string{"shop/deployment/billing/" + model.PlanHeldUnrelated}) || tl.rows[0].IncidentID != "inc-9" {
		t.Errorf("与查的那起无关：不自己执行，原因记在方案挂的那起上：%d 条，%v", len(h.cmds.reqs), got)
	}
}

type entityIncidents []*database.AIOpsIncident

func (e entityIncidents) ListByEntity(context.Context, string, []string, time.Time) ([]*database.AIOpsIncident, error) {
	return e, nil
}

// 读不到记录、没接上：核对不了，不自己执行
func TestAutoGuard_UnreadableHolds(t *testing.T) {
	for name, setup := range map[string]func(h *harness){
		"读库出错": func(h *harness) { h.records.err = errors.New("库忙") },
		"没接上":  func(h *harness) { h.svc.SetAutoGuard(AutoGuard{}) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			tl := h.withTimeline()
			h.autoReady(scaleAllowlist())
			setup(h)
			h.propose(t, scaleChange(3))
			h.svc.wg.Wait()
			if got := heldReasons(t, tl); len(h.cmds.reqs) != 0 || !slices.Equal(got, []string{"data/deployment/db/" + model.PlanHeldError}) {
				t.Errorf("核对不了就不自己执行：%d 条，%v", len(h.cmds.reqs), got)
			}
		})
	}
}

// 被这几道拦下的不占名额：第一条无关、没执行，第二条有关的照常自己执行
func TestAutoGuard_HeldDoesNotUseQuota(t *testing.T) {
	h := newHarness(t)
	h.addDeployment("shop", "billing")
	reports := h.autoReady(anywhere())
	reports.findings[7] = goodFindings
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, []model.InvestigationProposal{
		{Title: "无关", Change: changeOf(model.ChangeRestart, "kube-system", "coredns", nil)}, {Title: "有关", Change: restartOf("db")},
	}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	if len(h.cmds.reqs) != 1 || h.cmds.reqs[0].TargetName != "db" {
		t.Errorf("有关的那条照常执行：%+v", h.cmds.reqs)
	}
}

// AtlHyper 自己所在的命名空间：主控的、这个集群的 Agent 报的都认，叫什么名字都行。db 是装在同一个命名空间里的别的应用
func TestAutoGuard_OwnNamespaces(t *testing.T) {
	for name, setup := range map[string]func(h *harness){
		"主控所在": func(h *harness) { h.svc.guard.OwnNamespace = "data" },
		"Agent 所在": func(h *harness) {
			h.snaps.snap.AgentNamespace = "data"
			h.snaps.snap.Pods = append(h.snaps.snap.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: "data", Name: "station-0"},
				Containers: []cluster.PodContainerDetail{{Name: "station", Envs: []cluster.EnvVar{{Name: "AGENT_MASTER_TOKEN", ValueFrom: "secret:token"}}}}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			tl := h.withTimeline()
			h.autoReady(scaleAllowlist())
			setup(h)
			h.propose(t, scaleChange(3))
			h.svc.wg.Wait()
			if got := heldReasons(t, tl); len(h.cmds.reqs) != 0 || !slices.Equal(got, []string{"data/deployment/db/" + model.PlanHeldSystemNamespace}) {
				t.Errorf("自己所在的命名空间不自己动手：%d 条，%v", len(h.cmds.reqs), got)
			}
		})
	}
}

func (h *harness) addPod(namespace, name, ownerKind, owner string) {
	h.snaps.snap.Pods = append(h.snaps.snap.Pods, cluster.Pod{Summary: cluster.PodSummary{Namespace: namespace, Name: name, OwnerKind: ownerKind, OwnerName: owner}})
}

func replicaSetOf(namespace, name, deployment string) cluster.ReplicaSet {
	return cluster.ReplicaSet{CommonMeta: kube.CommonMeta{Namespace: namespace, Name: name, OwnerKind: "Deployment", OwnerName: deployment}}
}
