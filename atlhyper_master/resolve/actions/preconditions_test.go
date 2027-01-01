package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// goodFindings 有证实了的判断（db、web 各一条，对得到改的对象）、把握 0.9 的结构化结论：自动执行的依据够
const goodFindings = `{"summary":"s","rootCause":{"statement":"r"},"confirmed":[{"statement":"内存超限","basis":"最近 1 小时重启 3 次","entityKey":"data/deployment/db","key":"oom-kill"},{"statement":"连接池卡住","basis":"最近 1 小时没有新连接","entityKey":"data/deployment/web","key":"stuck-pool"}],"ruledOut":[],"open":[],"confidence":0.9}`

// scaleAllowlist 3 档、白名单里有 data 命名空间 Deployment 的调副本与重启，一份报告最多自己执行一条
func scaleAllowlist() PlanPolicy {
	return PlanPolicy{Propose: true, AutoExecute: true, MaxAutoPerReport: 1, Allowlist: []model.AutonomyRule{
		{Change: model.ChangeScale, TargetKinds: []string{"Deployment"}, Namespaces: []string{"data"}},
		{Change: model.ChangeRestart, TargetKinds: []string{"Deployment"}, Namespaces: []string{"data"}},
	}}
}

// autoReady 自动执行要的几项都齐：policy 生效；报告 7（inc-1 的深度分析）有依据、是最新的；快照是这一刻取的、HPA 一类采到了（没有 HPA）、
// 来自带序号的 Agent、工作负载带 UID
func (h *harness) autoReady(policy PlanPolicy) *fakeReports {
	h.policy.p = policy
	reports := &fakeReports{byIncident: map[string][]int64{"inc-1": {7}}, findings: map[int64]string{7: goodFindings}}
	h.svc.SetIncidentRouting(IncidentRouting{Reports: reports})
	h.snaps.mu.Lock()
	h.snaps.snap.FetchedAt = h.clock
	h.snaps.snap.AgentRunID, h.snaps.snap.SnapshotSeq = "run-a", 7
	withUIDs(h.snaps.snap)
	if h.snaps.snap.HPAs == nil {
		h.snaps.snap.HPAs = []cluster.HorizontalPodAutoscaler{}
	}
	h.snaps.mu.Unlock()
	return reports
}

// withUIDs 快照里的工作负载都带 UID（新版 Agent）；已有的不改
func withUIDs(s *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
	for i := range s.Deployments {
		if s.Deployments[i].Summary.UID == "" {
			s.Deployments[i].Summary.UID = fmt.Sprintf("00000000-0000-0000-0000-0000000001%02d", i)
		}
	}
	for i := range s.StatefulSets {
		if s.StatefulSets[i].Summary.UID == "" {
			s.StatefulSets[i].Summary.UID = fmt.Sprintf("00000000-0000-0000-0000-0000000002%02d", i)
		}
	}
	for i := range s.DaemonSets {
		if s.DaemonSets[i].Summary.UID == "" {
			s.DaemonSets[i].Summary.UID = fmt.Sprintf("00000000-0000-0000-0000-0000000003%02d", i)
		}
	}
	return s
}

// changingPolicy 第一次读（交报告时）是 first，之后（执行那一刻）是 then；thenErr 执行那一刻读档位出错
type changingPolicy struct {
	mu      sync.Mutex
	reads   int
	first   PlanPolicy
	then    PlanPolicy
	thenErr error
}

func (p *changingPolicy) PlanPolicy(context.Context) (PlanPolicy, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reads++
	if p.reads == 1 {
		return p.first, nil
	}
	return p.then, p.thenErr
}

func gapNeeds(gaps []model.PlanNeedGap) string {
	out := []string{}
	for _, g := range gaps {
		n := g.Need
		if g.Unverified {
			n += "?"
		}
		out = append(out, n)
	}
	return strings.Join(out, ",")
}

// 阳性对照：四项都齐时照旧不等批准直接执行；审计与方案都记下「批准时缺 0 项」
func TestAuto_AllNeedsMetExecutes(t *testing.T) {
	h := newHarness(t)
	h.autoReady(scaleAllowlist())
	p := h.propose(t, scaleChange(3))
	h.svc.wg.Wait()
	got := h.get(t, p.ID)
	if got.Status != model.PlanWatching || got.ApprovedBy != actorSystem || len(h.cmds.reqs) != 1 {
		t.Fatalf("四项都齐：自己执行：%s %q 指令 %d", got.Status, got.ApprovedBy, len(h.cmds.reqs))
	}
	if got.ApprovalGaps == nil || len(got.ApprovalGaps) != 0 || len(got.Gaps) != 0 {
		t.Errorf("批准时缺 0 项（不是 null）：%+v / %+v", got.ApprovalGaps, got.Gaps)
	}
	if len(h.audit.logs) != 1 || !h.audit.logs[0].Success || h.audit.logs[0].PlanGapsJSON != "[]" {
		t.Errorf("审计记成功、缺 0 项：%+v", h.audit.logs)
	}
}

// 四项各缺一项（或核对不了）：不自动执行、方案留在待批准；审计记 409 与缺的码，时间线记「没有自动执行」
func TestAuto_EachMissingNeedHolds(t *testing.T) {
	stale := func(h *harness) { h.snaps.snap.FetchedAt = h.clock.Add(-cluster.SnapshotStaleAfter - time.Minute) }
	for _, tc := range []struct {
		name   string
		change *model.PlanChange
		setup  func(h *harness, r *fakeReports)
		want   string
	}{
		{"快照太旧", scaleChange(3), func(h *harness, _ *fakeReports) { stale(h) }, "fresh_data"},
		{"快照没有取的时刻", scaleChange(3), func(h *harness, _ *fakeReports) { h.snaps.snap.FetchedAt = time.Time{} }, "fresh_data"},
		{"对象那一类这一轮没采到", scaleChange(3), func(h *harness, _ *fakeReports) {
			h.snaps.snap.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindDeployments}}
		}, "fresh_data"},
		{"调副本而 HPA 一类没采到", scaleChange(3), func(h *harness, _ *fakeReports) { h.snaps.snap.HPAs = nil }, "fresh_data"},
		{"快照不带序号（旧版 Agent）", scaleChange(3), func(h *harness, _ *fakeReports) { h.snaps.snap.AgentRunID, h.snaps.snap.SnapshotSeq = "", 0 }, "sequenced_agent"},
		{"重启也要快照带序号", restartChange(), func(h *harness, _ *fakeReports) { h.snaps.snap.AgentRunID, h.snaps.snap.SnapshotSeq = "", 0 }, "sequenced_agent"},
		{"事件进了恢复观察", scaleChange(3), func(h *harness, _ *fakeReports) { h.incidents.states = map[string]string{"inc-1": "recovery"} }, "incident_open"},
		{"把握 0.1", scaleChange(3), func(_ *harness, r *fakeReports) {
			r.findings[7] = `{"summary":"s","rootCause":{"statement":"没有负载证据"},"confirmed":[{"statement":"x","basis":"y"}],"ruledOut":[],"open":[],"confidence":0.1}`
		}, "evidence"},
		{"没有证实了的判断", scaleChange(3), func(_ *harness, r *fakeReports) {
			r.findings[7] = `{"summary":"s","rootCause":{"statement":"r"},"confirmed":[],"ruledOut":[],"open":[],"confidence":0.95}`
		}, "evidence"},
		{"旧的文字报告", scaleChange(3), func(_ *harness, r *fakeReports) { delete(r.findings, 7) }, "evidence"},
		{"有更新的深度分析", scaleChange(3), func(_ *harness, r *fakeReports) { r.byIncident["inc-1"] = []int64{7, 8} }, "latest_report"},
		{"读报告出错", scaleChange(3), func(_ *harness, r *fakeReports) { r.err = errors.New("库忙") }, "evidence?,latest_report?"},
		{"执行那一刻已不是 3 档", restartChange(), func(h *harness, _ *fakeReports) {
			h.svc.policy = &changingPolicy{first: scaleAllowlist(), then: PlanPolicy{Propose: true}}
		}, "authorized"},
		{"执行那一刻白名单已不含这一类", restartChange(), func(h *harness, _ *fakeReports) {
			then := scaleAllowlist()
			then.Allowlist = then.Allowlist[:1]
			h.svc.policy = &changingPolicy{first: scaleAllowlist(), then: then}
		}, "authorized"},
		{"执行那一刻读不到档位", restartChange(), func(h *harness, _ *fakeReports) {
			h.svc.policy = &changingPolicy{first: scaleAllowlist(), thenErr: errors.New("库忙")}
		}, "authorized?"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			tl := &fakeTimeline{}
			h.svc.SetIncidentTimeline(tl)
			reports := h.autoReady(scaleAllowlist())
			tc.setup(h, reports)
			p := h.propose(t, tc.change)
			h.svc.wg.Wait()
			got := h.get(t, p.ID)
			if got.Status != model.PlanProposed || len(h.cmds.reqs) != 0 || got.ApprovedBy != "" {
				t.Fatalf("缺一项不自动执行、留在待批准：%s 指令 %d", got.Status, len(h.cmds.reqs))
			}
			if len(h.audit.logs) != 1 || h.audit.logs[0].Success || h.audit.logs[0].StatusCode != 409 {
				t.Fatalf("审计记一条没执行：%+v", h.audit.logs)
			}
			var audited []model.PlanNeedGap
			if err := json.Unmarshal([]byte(h.audit.logs[0].PlanGapsJSON), &audited); err != nil || gapNeeds(audited) != tc.want {
				t.Errorf("审计记下缺的码 %q：%q %v", tc.want, h.audit.logs[0].PlanGapsJSON, err)
			}
			tl.mu.Lock()
			defer tl.mu.Unlock()
			if len(tl.rows) != 1 || tl.rows[0].EventType != aiops.TimelinePlanAutoHeld || tl.rows[0].IncidentID != "inc-1" {
				t.Fatalf("时间线记一条没有自动执行：%+v", tl.rows)
			}
			var d aiops.PlanStepDetail
			if err := json.Unmarshal([]byte(tl.rows[0].Detail), &d); err != nil || d.PlanID != p.ID || gapNeeds(d.Gaps) != tc.want {
				t.Errorf("时间线带上缺的几项 %q：%s", tc.want, tl.rows[0].Detail)
			}
			if got := h.activity.kinds(); len(got) != 0 {
				t.Errorf("没执行不通知：%v", got)
			}
		})
	}
}

// 阳性对照：同一起事件只多了后台摘要（不是深度分析）不算被取代，照旧自己执行
func TestAuto_NewerSummaryDoesNotSupersede(t *testing.T) {
	h := newHarness(t)
	r := h.autoReady(scaleAllowlist())
	r.byIncident["inc-1"] = []int64{7, 9}
	r.roles = map[int64]string{9: "background"}
	p := h.propose(t, scaleChange(3))
	h.svc.wg.Wait()
	if got := h.get(t, p.ID); got.Status != model.PlanWatching {
		t.Errorf("后台摘要不取代调查：自己执行：%s", got.Status)
	}
}

// 没自动执行的不占这份报告的名额：第一条缺数据没执行，第二条照常自己执行
func TestAuto_HeldDoesNotUseQuota(t *testing.T) {
	h := newHarness(t)
	h.autoReady(scaleAllowlist())
	h.snaps.snap.HPAs = nil // 调副本判不了归不归 HPA 管；重启不看 HPA
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", 7, []model.InvestigationProposal{
		{Title: "加副本", Change: scaleChange(3)}, {Title: "重启", Change: restartChange()},
	}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	list, _ := plansIn(h.svc, context.Background(), "c1", "inc-1")
	status := map[string]string{}
	for _, p := range list {
		status[p.Title] = p.Status
	}
	if status["加副本"] != model.PlanProposed || status["重启"] != model.PlanWatching {
		t.Errorf("缺数据的留在待批准、不占名额，下一条照常执行：%v", status)
	}
}

// 人批准：缺的几项随详情给（同一个判断），批准照常放行；批准那一刻缺的几项记进方案、时间线
func TestApprove_HumanSeesAndRecordsGaps(t *testing.T) {
	h := newHarness(t)
	tl := &fakeTimeline{}
	h.svc.SetIncidentTimeline(tl)
	r := h.autoReady(PlanPolicy{Propose: true})
	r.findings[7] = `{"summary":"s","rootCause":{"statement":"r"},"confirmed":[],"ruledOut":[],"open":[],"confidence":0.3}`
	h.snaps.snap.FetchedAt = h.clock.Add(-time.Hour)
	p := h.propose(t, memChange("1Gi"))
	if gapNeeds(p.Gaps) != "fresh_data,evidence" {
		t.Fatalf("详情给出现在缺的几项：%+v", p.Gaps)
	}
	if p.ApprovalGaps != nil {
		t.Errorf("还没批准：批准时的缺项为 null：%+v", p.ApprovalGaps)
	}
	got := h.approveAndWait(t, p.ID)
	if got.Status != model.PlanWatching || got.ApprovedBy != "alice" {
		t.Fatalf("人批准不拦：%s %q", got.Status, got.ApprovedBy)
	}
	if gapNeeds(got.ApprovalGaps) != "fresh_data,evidence" || len(got.Gaps) != 0 {
		t.Errorf("批准那一刻缺的几项记进方案：%+v，批准后不再算现在的：%+v", got.ApprovalGaps, got.Gaps)
	}
	tl.mu.Lock()
	defer tl.mu.Unlock()
	var d aiops.PlanStepDetail
	if len(tl.rows) == 0 || tl.rows[0].EventType != aiops.TimelinePlanApproved || json.Unmarshal([]byte(tl.rows[0].Detail), &d) != nil || gapNeeds(d.Gaps) != "fresh_data,evidence" {
		t.Errorf("批准那一条时间线带上缺的几项：%+v", tl.rows)
	}
}

// 改版前就批准了的方案（没记批准时的缺项）：读出来为 null，不当成都齐；还待批准的按现在的数据算缺项、不报错
func TestApprove_OldRowsReadAsBefore(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	p := h.propose(t, memChange("1Gi"))
	row, err := h.svc.repo.Get(ctx, p.ID)
	if err != nil || row.ApprovalGapsJSON != "" {
		t.Fatalf("待批准的方案没记批准时的缺项：%q %v", row.ApprovalGapsJSON, err)
	}
	old := *row
	old.Status, old.ApprovedBy, old.ApprovedAt = model.PlanWatching, "alice", h.clock
	if ok, err := h.svc.repo.Transition(ctx, &old, model.PlanProposed, database.ActionPlanStep{At: h.clock, Status: model.PlanWatching, Actor: "alice"}); !ok || err != nil {
		t.Fatalf("模拟改版前批准的方案：%v %v", ok, err)
	}
	got := h.get(t, p.ID)
	if got.ApprovalGaps != nil || got.Gaps == nil || len(got.Gaps) != 0 {
		t.Errorf("改版前批准的：批准时缺项为 null、现在的缺项为空数组：%+v / %+v", got.ApprovalGaps, got.Gaps)
	}
	b, _ := json.Marshal(got)
	if !strings.Contains(string(b), `"approvalGaps":null`) || !strings.Contains(string(b), `"gaps":[]`) {
		t.Errorf("JSON 里没记的写 null：%s", b)
	}
}

// 详情里核对不了的项标出来（读事件、读报告出错），不报错、不当成齐了
func TestGaps_UnverifiedShownNotFailed(t *testing.T) {
	h := newHarness(t)
	r := h.autoReady(PlanPolicy{Propose: true})
	p := h.propose(t, memChange("1Gi"))
	h.incidents.err = errors.New("库忙")
	r.err = errors.New("库忙")
	got := h.get(t, p.ID)
	if gapNeeds(got.Gaps) != "incident_open?,evidence?,latest_report?" {
		t.Errorf("核对不了的按缺标出：%+v", got.Gaps)
	}
	h.incidents.err, r.err = nil, nil
	h.svc.SetIncidentRouting(IncidentRouting{})
	if got := h.get(t, p.ID); gapNeeds(got.Gaps) != "evidence?,latest_report?" {
		t.Errorf("没接上报告：依据与是否最新核对不了：%+v", got.Gaps)
	}
}
