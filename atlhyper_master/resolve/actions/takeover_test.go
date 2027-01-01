package actions

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// hpaListAs 调副本的方案下发时看到的 HPA 一类：
// collected = 这一轮采到了、没有 HPA；managed = 这一轮采到了、归 HPA 管；
// reused = 这一轮没采到、沿用上一次的空列表；failed = 这一轮采集失败、已留空；absent = Agent 没带这一类（列表为 nil）
func hpaListAs(s *cluster.ClusterSnapshot, kind string, at time.Time) *cluster.ClusterSnapshot {
	s.HPAs = []cluster.HorizontalPodAutoscaler{}
	switch kind {
	case "managed":
		s.HPAs = hpaSnap().HPAs
	case "reused":
		return takenAt(s, at, false, cluster.StaleKindHPAs)
	case "failed":
		s.HPAs = nil
		return takenAt(s, at, true, cluster.StaleKindHPAs)
	case "absent":
		s.HPAs = nil
	}
	return takenAt(s, at, false)
}

// hpasCollected 这一轮采到了 HPA 一类、没有 HPA（调副本重发、改回去要这样才判得了不归 HPA 管）
func hpasCollected(s *cluster.ClusterSnapshot) *cluster.ClusterSnapshot {
	s.HPAs = []cluster.HorizontalPodAutoscaler{}
	return s
}

// notMetAfterScale 调到 3 份之后观察期满、可用副本没达标的快照（现值是方案设的 3）
func notMetAfterScale(at time.Time) *cluster.ClusterSnapshot {
	s := deploySnap(2, "512Mi")
	n := int32(3)
	d := &s.Deployments[0]
	d.Spec.Replicas = &n
	d.Summary.Replicas, d.Summary.Updated, d.Summary.Available, d.Summary.Unavailable = n, n, 1, 2
	return s
}

// 调副本下发前的托管核对：四条不经批准的下发路径（重启后接手重发、第一次改回去、改回意图已写而历史里没有、改回指令没被取走）
// 都要 HPA 一类这一轮真采到了才发；归 HPA 管的停下、记原因。对照：这一轮采到了、没有 HPA 的照发一次
func TestTakeover_ScaleNeedsHPAsCollected(t *testing.T) {
	kinds := []string{"collected", "managed", "reused", "failed", "absent"}
	for _, phase := range []string{"adopt", "rollback", "resume", "withdrawn"} {
		for _, kind := range kinds {
			t.Run(phase+"/"+kind, func(t *testing.T) {
				h := newHarness(t)
				p := h.propose(t, scaleChange(3))
				before := 0
				wantStat, wantCode := "", ""
				switch phase {
				case "adopt":
					h.orphanExecuting(t, p.ID, command.StatusTimeout) // 上一条没被取走、对象还是原值：本来该重发
					h.setSnap(hpaListAs(deploySnap(2, "512Mi"), kind, h.clock))
					wantStat, wantCode = model.PlanExecuting, ""
					if kind == "managed" {
						wantStat, wantCode = model.PlanFailed, model.PlanCodeResumeManaged
					}
				default:
					h.setSnap(hpaListAs(deploySnap(2, "512Mi"), "collected", h.clock))
					h.approveAndWait(t, p.ID)
					before = 1
					wantStat, wantCode = model.PlanRollingBack, ""
					if phase == "rollback" {
						wantStat = model.PlanWatching
					}
					if phase != "rollback" {
						records := h.rollingBackWithIntent(t, p.ID)
						if phase == "withdrawn" {
							records.set(intentCmd, command.StatusTimeout)
						}
					}
					h.clock = h.clock.Add(11 * time.Minute)
					h.setSnap(hpaListAs(notMetAfterScale(h.clock), kind, h.clock))
					if kind == "managed" {
						wantStat, wantCode = model.PlanFailed, model.PlanCodeResumeManaged
						if phase == "rollback" {
							wantCode = model.PlanCodeRollbackManaged
						}
					}
				}
				tickAndSettle(h.svc)
				h.svc.wg.Wait()
				got := h.get(t, p.ID)
				sent := h.issued() - before
				if kind == "collected" {
					if sent != 1 {
						t.Errorf("对照：采到了、没有 HPA 照发一次，实际 %d 条（%s %s）", sent, got.Status, lastCode(got))
					}
					return
				}
				code := ""
				if wantCode != "" {
					code = lastCode(got)
				}
				if sent != 0 || got.Status != wantStat || code != wantCode {
					t.Errorf("不下发：新发 %d 条，%s %q（要 %s %q）", sent, got.Status, code, wantStat, wantCode)
				}
			})
		}
	}
}

// 第一次改回去之前对象已被接管（归 HPA 管、或开了自动同步 / 自动纠偏的 Argo CD）：不改回，停下、记 rollback_managed；
// 对照：只开了自动同步、没开自动纠偏以外的情况见 TestPlan_ArgoManaged（照常执行）
func TestTakeover_FirstRollbackStopsWhenManaged(t *testing.T) {
	for _, tc := range []struct {
		name string
		snap func(at time.Time) *cluster.ClusterSnapshot
	}{
		{"Argo CD 自动同步加自动纠偏", func(at time.Time) *cluster.ClusterSnapshot {
			s := argoSnapWith(true, true)
			s.HPAs = []cluster.HorizontalPodAutoscaler{}
			d := &s.Deployments[0]
			d.Summary.Available, d.Summary.Unavailable = 1, 1
			d.Template.Containers[0].Limits = map[string]string{"memory": "1Gi"}
			return takenAt(s, at, false)
		}},
		{"Argo CD 只开自动同步", func(at time.Time) *cluster.ClusterSnapshot {
			s := argoSnapWith(true, false)
			s.HPAs = []cluster.HorizontalPodAutoscaler{}
			d := &s.Deployments[0]
			d.Summary.Available, d.Summary.Unavailable = 1, 1
			d.Template.Containers[0].Limits = map[string]string{"memory": "1Gi"}
			return takenAt(s, at, false)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			h.clock = h.clock.Add(11 * time.Minute)
			h.setSnap(tc.snap(h.clock))
			tickAndSettle(h.svc)
			h.svc.wg.Wait()
			got := h.get(t, p.ID)
			if h.issued() != 1 || got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeRollbackManaged {
				t.Errorf("不改回、停下：共发 %d 条，%s %q", h.issued(), got.Status, lastCode(got))
			}
		})
	}
	// 对照：没被接管的照常改回
	h := newHarness(t)
	p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
	h.clock = h.clock.Add(11 * time.Minute)
	h.setSnap(takenAt(deploySnap(1, "1Gi"), h.clock, false))
	tickAndSettle(h.svc)
	h.svc.wg.Wait()
	if got := h.get(t, p.ID); h.issued() != 2 || got.Status != model.PlanRolledBack {
		t.Errorf("对照：照常改回，共发 %d 条，%s", h.issued(), got.Status)
	}
}

// 第一次改回去时 HPA 一类一直没采到：观察期满后最多顺延 noDataGrace，过了按没数据记失败（不改回，留给人）；期间采到了再照常判
func TestTakeover_FirstRollbackHPAUnknownBecomesNoData(t *testing.T) {
	h := newHarness(t)
	h.setSnap(hpaListAs(deploySnap(2, "512Mi"), "collected", h.clock))
	p := h.approveAndWait(t, h.propose(t, scaleChange(3)).ID)
	h.clock = h.clock.Add(11 * time.Minute)
	h.setSnap(hpaListAs(notMetAfterScale(h.clock), "reused", h.clock))
	tickAndSettle(h.svc)
	if got := h.get(t, p.ID); got.Status != model.PlanWatching || h.issued() != 1 {
		t.Fatalf("宽限期内仍在观察、不改回：%s，共发 %d 条", got.Status, h.issued())
	}
	h.clock = h.clock.Add(noDataGrace)
	h.setSnap(hpaListAs(notMetAfterScale(h.clock), "reused", h.clock))
	tickAndSettle(h.svc)
	h.svc.wg.Wait()
	if got := h.get(t, p.ID); got.Status != model.PlanFailed || lastCode(got) != model.PlanCodeNoData || h.issued() != 1 {
		t.Errorf("过了宽限期按没数据：%s %q，共发 %d 条", got.Status, lastCode(got), h.issued())
	}
}
