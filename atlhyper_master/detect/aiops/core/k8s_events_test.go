package core

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/k8sevents"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
	"AtlHyper/model_v3/testtools"
)

// podEvent 与 Agent 报上来的同形：对象是 checkout 的 Pod
func podEvent(uid, typ, reason, msg string, count int32, first, last time.Time) cluster.Event {
	return cluster.Event{
		CommonMeta: kube.CommonMeta{UID: uid, Name: "checkout-7d-a." + uid, Namespace: "shop", Kind: "Event"},
		Type:       typ, Reason: reason, Message: msg, Count: count, FirstTimestamp: first, LastTimestamp: last,
		InvolvedObject: kube.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "checkout-7d-a", APIVersion: "v1"},
	}
}

// k8sEventRound 一轮：按这份快照建依赖图、归并，之后记成员的 K8s 事件
func k8sEventRound(e *engine, snap *cluster.ClusterSnapshot, at time.Time) {
	e.corr.Update(impactCluster, correlator.BuildFromSnapshot(impactCluster, snap, snap.OTel, nil))
	e.recordK8sEvents(impactCluster, snap, e.updateLinks(impactCluster, map[string]string{coPod: coSubject}, at), at)
}

// 事件进行中记下成员的 K8s 事件（含拉取镜像这种 Normal）；之后快照里已经没有了（K8s 过期）仍读得到。
// 对照：测试工具名单的来源不记；K8s 事件这一轮是沿用的（没采到）时不记、次数也不变；事件恢复之后不再记
func TestCaptureK8sEvents_NormalPullKept(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	e := impactEngine(t, nil, t0)
	e.k8sEvents = k8sevents.NewTracker()
	e.testTools = testtools.List{EventAPIPrefixes: []string{"tool.example.com/"}}
	ctx := context.Background()

	pull := podEvent("u1", "Normal", "Pulling", `Pulling image "registry.example.com/pause:3.10"`, 6, t0, t0.Add(time.Minute))
	kill := podEvent("u2", "Normal", "Killing", "Stopping container app", 5, t0, t0.Add(time.Minute))
	tool := podEvent("u3", "Normal", "Injected", "x", 1, t0, t0)
	tool.InvolvedObject.APIVersion = "tool.example.com/v1"
	snap := impactSnap(0)
	snap.Events = []cluster.Event{pull, kill, tool}
	k8sEventRound(e, snap, t0.Add(10*time.Second))
	k8sEventRound(e, snap, t0.Add(20*time.Second)) // 同一份又来一轮：次数不虚增

	expired := impactSnap(0) // K8s 过期了：快照里已经没有
	k8sEventRound(e, expired, t0.Add(time.Hour))
	got := e.IncidentK8sEvents(ctx, coIncident)
	if len(got) != 2 {
		t.Fatalf("快照里已经没有时仍读得到两条（测试工具的那条不记）：%+v", got)
	}
	byReason := map[string]aiops.IncidentK8sEvent{}
	for _, ev := range got {
		byReason[ev.Reason] = ev
	}
	if p := byReason["Pulling"]; p.Count != 6 || p.Type != "Normal" || p.Message != pull.Message || p.InvolvedKind != "Pod" || p.Name != "checkout-7d-a" {
		t.Errorf("拉取镜像一行 = %+v", p)
	}
	if k := byReason["Killing"]; k.Count != 5 {
		t.Errorf("Killing 次数取 K8s 记的 5（两轮不相加）：%+v", k)
	}

	// 这一轮的 K8s 事件是沿用上一轮的：不记、次数不变
	stale := impactSnap(0)
	kill.Count = 50
	stale.Events = []cluster.Event{kill}
	stale.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindEvents, LastSuccessAt: t0}}
	k8sEventRound(e, stale, t0.Add(time.Hour+10*time.Second))
	for _, ev := range e.IncidentK8sEvents(ctx, coIncident) {
		if ev.Reason == "Killing" && ev.Count != 5 {
			t.Errorf("没采到的一轮不记：Killing ×%d", ev.Count)
		}
	}

	// 恢复观察：之后的轮不再记
	e.sm.RestoreEntry(&aiops.StateMachineEntry{ClusterID: impactCluster, SubjectKey: coSubject, CurrentState: aiops.StateRecovery,
		IncidentID: coIncident, EpisodeStartedAt: t0.Unix(), LastRFinal: 0.1, RootCause: coPod})
	fresh := impactSnap(0)
	fresh.Events = []cluster.Event{kill, podEvent("u9", "Warning", "BackOff", "Back-off", 3, t0, t0.Add(2*time.Hour))}
	k8sEventRound(e, fresh, t0.Add(2*time.Hour))
	if after := e.IncidentK8sEvents(ctx, coIncident); len(after) != 2 {
		t.Errorf("恢复之后不再记：%+v", after)
	}
}

// 被连带对象到上限：库按同一个上限判（重启后内存里从零数起也挡得住），没记上的记一笔，详情给 impactsLimit
func TestImpacts_CapShownInDetail(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	e := impactEngine(t, nil, t0)
	var rows []*database.AIOpsIncidentImpact
	for i := 0; i <= aiops.IncidentImpactsMax; i++ {
		rows = append(rows, &database.AIOpsIncidentImpact{IncidentID: coIncident, ClusterID: impactCluster, EntityKey: fmt.Sprintf("shop/service/caller-%03d", i),
			Kind: "service", Via: impactCheckout, Edge: "calls", Source: aiops.ImpactSourceCallerEdge, FirstSeen: t0, LastSeen: t0, FailedCalls: 6})
	}
	e.incidentStore.ApplyImpacts(context.Background(), rows, nil)
	detail, _ := e.incidentStore.GetIncident(context.Background(), coIncident)
	if len(detail.Impacts) != aiops.IncidentImpactsMax || detail.ImpactsLimit == nil || *detail.ImpactsLimit != aiops.IncidentImpactsMax {
		t.Fatalf("只记前 %d 个：%d 个，impactsLimit %v", aiops.IncidentImpactsMax, len(detail.Impacts), detail.ImpactsLimit)
	}
}
