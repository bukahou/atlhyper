package actions

import (
	"encoding/json"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

// findingsAbout 把握 0.9、证实了一条判断的结论，判断的实体是 entityKey
func findingsAbout(t *testing.T, entityKey, basis string) string {
	t.Helper()
	b, err := json.Marshal(model.InvestigationFindings{Summary: "s", RootCause: model.InvestigationRoot{Statement: "r", EntityKey: "data/deployment/db"},
		Confirmed: []model.InvestigationPoint{{Statement: "db 的内存超限", Basis: basis, EntityKey: entityKey, Key: "oom-kill"}}, Confidence: 0.9})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 自动执行的每条改动都要指得到一条依据：证实了的判断说的就是它改的对象、它名下的 Pod 或它背后的服务。
// 说的是别的对象、没写是哪个对象（文字里提到名字不算）、没写依据的 → 不自动执行、写明缺哪一项；人批准照常，记下缺的
func TestAuto_EachChangeNeedsEvidence(t *testing.T) {
	const basis = "最近 1 小时重启 3 次"
	for name, tc := range map[string]struct {
		entityKey, basis string
		ok               bool
	}{
		"就是改的对象":    {"data/deployment/db", basis, true},
		"它名下的 Pod":  {"data/pod/db-7f-a", basis, true},
		"它背后的服务":    {"data/service/db-svc", basis, true},
		"别的 Pod":    {"data/pod/web-1", basis, false},
		"别的服务":      {"data/service/web", basis, false},
		"同名的别的命名空间": {"other/deployment/db", basis, false},
		"没写是哪个对象":   {"", basis, false},
		"没写依据":      {"data/deployment/db", " ", false},
		"认不出的实体写法":  {"db", basis, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			s := deploySnap(2, "512Mi")
			s.ReplicaSets = []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Name: "db-7f", Namespace: "data", OwnerKind: "Deployment", OwnerName: "db"}}}
			s.Pods = []cluster.Pod{
				{Summary: cluster.PodSummary{Name: "db-7f-a", Namespace: "data", OwnerKind: "ReplicaSet", OwnerName: "db-7f"}, Labels: map[string]string{"app": "db"}},
				{Summary: cluster.PodSummary{Name: "web-1", Namespace: "data"}, Labels: map[string]string{"app": "web"}},
			}
			s.Services = []cluster.Service{
				{Summary: cluster.ServiceSummary{Name: "db-svc", Namespace: "data"}, Selector: map[string]string{"app": "db"}},
				{Summary: cluster.ServiceSummary{Name: "web", Namespace: "data"}, Selector: map[string]string{"app": "web"}},
			}
			h.setSnap(s)
			timeline := h.withTimeline()
			h.autoReady(scaleAllowlist()).findings[7] = findingsAbout(t, tc.entityKey, tc.basis)
			p := h.propose(t, scaleChange(3))
			h.svc.wg.Wait()
			p = h.get(t, p.ID)
			if tc.ok {
				if p.ApprovedBy != model.PlanActorSystem || len(p.Evidence) != 1 || p.Evidence[0].Key != "oom-kill" || p.Evidence[0].Basis != basis {
					t.Fatalf("自动执行、记下凭的是哪一条：%s %s %+v", p.Status, gapNeeds(p.Gaps), p.Evidence)
				}
				if hidden := p.Redacted(true, false, true); hidden.Evidence != nil || p.Evidence == nil {
					t.Error("没有查看 AI 分析的权限时不给，原对象不变")
				}
				return
			}
			if p.Status != model.PlanProposed || gapNeeds(p.Gaps) != model.PlanNeedChangeEvidence || p.Evidence == nil || len(p.Evidence) != 0 {
				t.Fatalf("没有自动执行、缺的是依据：%s %s %+v", p.Status, gapNeeds(p.Gaps), p.Evidence)
			}
			if types := timelineTypes(timeline); len(types) == 0 || types[0] != aiops.TimelinePlanAutoHeld || !strings.Contains(timeline.rows[0].Detail, model.PlanNeedChangeEvidence) {
				t.Errorf("时间线写明缺哪一项：%v", types)
			}
			if got := h.approveAndWait(t, p.ID); got.Status != model.PlanWatching || gapNeeds(got.ApprovalGaps) != model.PlanNeedChangeEvidence {
				t.Errorf("人批准照常、记下缺的：%s %s", got.Status, gapNeeds(got.ApprovalGaps))
			}
		})
	}
}

// 改版前建的方案没对过依据：按核对不了算；不是调查给的没有这一项
func TestAuto_EvidenceNotRecorded(t *testing.T) {
	h := newHarness(t)
	h.autoReady(PlanPolicy{Propose: true})
	p := h.propose(t, scaleChange(3))
	if _, err := h.db.Conn.Exec(`UPDATE action_plans SET evidence_json = '' WHERE id = ?`, p.ID); err != nil {
		t.Fatal(err)
	}
	if got := h.get(t, p.ID); gapNeeds(got.Gaps) != model.PlanNeedChangeEvidence+"?" || got.Evidence != nil {
		t.Errorf("没对过：%s %+v", gapNeeds(got.Gaps), got.Evidence)
	}
	manual, err := h.svc.ProposeChange(t.Context(), "c1", model.PlanSourceManual, *scaleChange(4), "alice")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(gapNeeds(manual.Gaps), model.PlanNeedChangeEvidence) || manual.Evidence != nil {
		t.Errorf("手动建的没有这一项：%s", gapNeeds(manual.Gaps))
	}
}
