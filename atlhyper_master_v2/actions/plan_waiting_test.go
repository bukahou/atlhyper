package actions

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// saidWaiting 说过的几次，每次写成「事件：标题@挂的事件、…」
func (h *harness) saidWaiting() []string {
	h.activity.mu.Lock()
	defer h.activity.mu.Unlock()
	out := []string{}
	for _, a := range h.activity.waiting {
		parts := make([]string, len(a.Waiting))
		for i, w := range a.Waiting {
			parts[i] = w.Title + "@" + w.IncidentID
		}
		out = append(out, a.IncidentID+"："+strings.Join(parts, "、"))
	}
	return out
}

func (h *harness) wantWaiting(t *testing.T, want ...string) {
	t.Helper()
	if got := h.saidWaiting(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("说「有方案在等人批准」：\n%s\n期望：\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// 一次调查给出几份方案：只说一次、一次说全（挂在改动的对象自己的事件上的也在里面），带上各自改什么
func TestPlanWaiting_OneInvestigationSaidOnce(t *testing.T) {
	h := newHarness(t)
	h.addDeployment("data", "web")
	h.svc.SetIncidentRouting(IncidentRouting{Entities: &fakeEntityIncidents{byKey: map[string][]*database.AIOpsIncident{
		"data/deployment/web": {{ID: "inc-web", Subject: "data/deployment/web", State: string(aiops.StateIncident)}},
	}}})
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, []model.InvestigationProposal{
		{Title: "只是建议，没有改动"},
		{Title: "调大内存", Change: memChange("1Gi")},
		{Title: "重启 web", Change: changeOf(model.ChangeRestart, "data", "web", nil)},
	}); err != nil {
		t.Fatal(err)
	}
	h.wantWaiting(t, "inc-1：调大内存@inc-1、重启 web@inc-web")
	said := h.activity.waiting[0]
	first := said.Waiting[0]
	var change model.PlanChange
	if err := json.Unmarshal([]byte(first.Change), &change); err != nil || change.Limits["memory"] != "1Gi" || first.Target != "data/deployment/db" || first.ID == "" || !first.Superseded {
		t.Errorf("要带上编号、对象、改什么、新的调查会不会取代它：%+v %v", first, err)
	}
	if said.At.IsZero() || said.Actor != actorSystem {
		t.Errorf("时刻与谁建的：%+v", said)
	}
	// 之后每一轮观察都不再说
	tickAndSettle(h.svc)
	h.wantWaiting(t, "inc-1：调大内存@inc-1、重启 web@inc-web")
}

// 新装、没动过档位的：不生成方案，也就不会多收到这一条
func TestPlanWaiting_DefaultInstallSaysNothing(t *testing.T) {
	h := newHarness(t)
	h.svc.policy, _ = autonomyForTest(t, "")
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, []model.InvestigationProposal{{Title: "调大内存", Change: memChange("1Gi")}}); err != nil {
		t.Fatal(err)
	}
	if p, err := h.svc.ProposeProfile(context.Background(), "c1", "inc-1", captureChange("db-a"), slowReason()); err != nil || p != nil {
		t.Fatalf("默认档位不提抓剖析：%+v %v", p, err)
	}
	h.wantWaiting(t)
}

// 「自己动手」档：自己执行了的不说（它有自己的通知）；白名单外的、轮到它时没执行成留给人的照说
func TestPlanWaiting_AutoExecutedNotSaid(t *testing.T) {
	h := newHarness(t)
	h.addDeployment("data", "web")
	h.autoReady(PlanPolicy{Propose: true, AutoExecute: true, MaxAutoPerReport: 1, Allowlist: []model.AutonomyRule{
		{Change: model.ChangeScale, TargetKinds: []string{"Deployment"}, Namespaces: []string{"data"}},
	}})
	n := int32(3)
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, []model.InvestigationProposal{
		{Title: "加副本", Change: scaleChange(3)},
		{Title: "名额用完的", Change: changeOf(model.ChangeScale, "data", "web", &n)},
		{Title: "白名单外的", Change: memChange("1Gi")},
	}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	if got := h.activity.kinds(); strings.Join(got, ",") != "plan_auto_executed/" {
		t.Fatalf("第一份自己执行：%v", got)
	}
	h.wantWaiting(t, "inc-1：名额用完的@inc-1、白名单外的@inc-1")
}

// 批准了也不会执行的也说一声，写明要人去哪里改：归开了自动同步的 Argo CD 管的带上仓库、目录与字段；归 HPA 管的带上是哪个 HPA
func TestPlanWaiting_EditedElsewhereSaidWithWhere(t *testing.T) {
	h := newHarness(t)
	h.snaps.snap = argoSnap(true)
	h.snaps.snap.ArgoApps[0].RepoURL = "https://example-user@git.example.com/infra.git"
	p := h.propose(t, memChange("1Gi"))
	if p.ManualEdit != model.PlanEditGit {
		t.Fatalf("要去 git 里改：%q", p.ManualEdit)
	}
	h.wantWaiting(t, "inc-1："+p.Title+"@inc-1")
	w := h.activity.waiting[0].Waiting[0]
	want := aiops.PlanGitPlace{Repo: "https://git.example.com/infra.git", Path: "apps/data/dev",
		Edits: []aiops.PlanGitEdit{{Field: "spec.template.spec.containers[name=postgres].resources.limits.memory", Value: "1Gi"}}}
	if w.ManualEdit != model.PlanEditGit || w.Git == nil || !reflect.DeepEqual(*w.Git, want) {
		t.Errorf("带上去哪改、改什么（地址里的用户名去掉）：%+v %+v", w, w.Git)
	}

	h2 := newHarness(t)
	h2.snaps.snap = hpaSnap()
	if p := h2.propose(t, scaleChange(3)); p.ManualEdit != model.PlanEditHPA {
		t.Fatalf("要去改 HPA：%q", p.ManualEdit)
	}
	if w := h2.activity.waiting[0].Waiting[0]; w.ManualEdit != model.PlanEditHPA || w.HPA == nil || *w.HPA != (aiops.PlanHPARange{Name: "db-hpa", Min: 2, Max: 8, Current: 2}) {
		t.Errorf("带上是哪个 HPA：%+v %+v", w, w.HPA)
	}
}

// 批准了就会执行的不写去哪改：不归它们管、没开自动同步、重启、改资源；结束了的也不写
func TestPlan_ManualEditEmptyWhenApprovable(t *testing.T) {
	restart := &model.PlanChange{Kind: model.ChangeRestart, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}}
	for name, c := range map[string]struct {
		snap   *cluster.ClusterSnapshot
		change *model.PlanChange
	}{
		"不归它们管":    {deploySnap(2, "512Mi"), memChange("1Gi")},
		"没开自动同步":   {argoSnapWith(false, false), memChange("1Gi")},
		"重启不改清单":   {argoSnap(true), restart},
		"改资源不归HPA": {hpaSnap(), memChange("1Gi")},
	} {
		h := newHarness(t)
		h.snaps.snap = c.snap
		p := h.propose(t, c.change)
		if p.ManualEdit != "" || h.activity.waiting[0].Waiting[0].ManualEdit != "" {
			t.Errorf("%s：批准了就会执行，实际 %q", name, p.ManualEdit)
		}
	}
	h := newHarness(t)
	h.snaps.snap = argoSnap(true)
	p := h.propose(t, memChange("1Gi"))
	if _, err := h.svc.Keep(context.Background(), p.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.svc.Get(context.Background(), p.ID); got.ManualEdit != "" {
		t.Errorf("只保留、结束了的不再要人去改：%q", got.ManualEdit)
	}
}

// 规则提的抓剖析也要人批准：建的那一次说，同一起事件再判到它时不再说
func TestPlanWaiting_ProfileSaidOnce(t *testing.T) {
	h, _ := captureHarness(t)
	for range 2 {
		if _, err := h.svc.ProposeProfile(context.Background(), "c1", "inc-1", captureChange("db-a"), slowReason()); err != nil {
			t.Fatal(err)
		}
	}
	h.wantWaiting(t, "inc-1：@inc-1")
	if w := h.activity.waiting[0].Waiting[0]; w.Superseded {
		t.Errorf("规则提的不会被新的调查取代：%+v", w)
	}
}

// 容量页上人自己点着生成的、不挂在事件上：不说
func TestPlanWaiting_MadeByPersonNotSaid(t *testing.T) {
	h := newHarness(t)
	if _, err := h.svc.ProposeChange(context.Background(), "c1", model.PlanSourceCapacity, *memChange("768Mi"), "alice"); err != nil {
		t.Fatal(err)
	}
	h.wantWaiting(t)
}
