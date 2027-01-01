package atlhyper_master_v2

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// 一个 DNS 的 Pod 不答：在 DNS 的工作负载上开一起「中」，不升级、不通知；全不答：「严重」，不因为 K8s 说副本够数就封住
func TestPlatform_DNS(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, _ := platformRig(t, "edge-1")
		w.dnsDown["cp-1"] = time.Now().Add(5 * time.Second)
		r.run(10*time.Minute, tenSeconds)
		created := r.transitions(aiops.TransitionCreated)
		if r.subjectsOf(created) != "kube-system/deployment/coredns" || created[0].severity != "medium" {
			t.Fatalf("开了 %+v", created)
		}
		if got := len(r.transitions(aiops.TransitionEscalated)) + len(r.sent()); got != 0 {
			t.Errorf("一个 Pod 不答不该升级、通知：%v", r.sent())
		}
		w.dnsDown["cp-2"] = time.Now()
		r.run(3*time.Minute, tenSeconds)
		raised := r.transitions(aiops.TransitionEscalated)
		if len(raised) != 1 || raised[0].severity != "critical" {
			t.Errorf("全不答：%+v", raised)
		}
		w.dnsDown = map[string]time.Time{}
		r.run(12*time.Minute, tenSeconds)
		if back := r.transitions(aiops.TransitionRecoveryStarted); len(back) != 1 || back[0].transition.SubjectGone {
			t.Errorf("恢复：%+v", back)
		}
	})
}

// etcd 出事、K8s 的列表一起采不到：快照里没有节点、没有 Pod、没有指标，照样开得出来
func TestPlatform_WhenNothingElseIsCollected(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, c := platformRig(t, "edge-1")
		attach, broke := c.extra, time.Now().Add(5*time.Second)
		c.extra = func(snap *cluster.ClusterSnapshot, now time.Time) {
			attach(snap, now)
			if now.Before(broke) {
				return
			}
			snap.Nodes, snap.Pods, snap.Deployments, snap.ReplicaSets, snap.Services, snap.Events, snap.OTel = nil, nil, nil, nil, nil, nil, nil
			for _, kind := range []string{cluster.StaleKindNodes, cluster.StaleKindPods, cluster.StaleKindReplicaSets, cluster.StaleKindServices, cluster.StaleKindEvents, cluster.StaleKindJobs} {
				snap.StaleKinds = append(snap.StaleKinds, cluster.StaleKind{Kind: kind, LastSuccessAt: broke, Unavailable: true})
			}
		}
		for _, n := range []string{"cp-1", "cp-2", "cp-3"} {
			w.etcdDown[n] = broke
		}
		r.run(4*time.Minute, tenSeconds)
		created := r.transitions(aiops.TransitionCreated)
		if got := r.subjectsOf(created); got != "_cluster/node/cp-1 _cluster/node/cp-2 _cluster/node/cp-3" {
			t.Fatalf("开了 %s", got)
		}
		for _, e := range created {
			if e.severity != "critical" || e.at.Sub(broke) > 100*time.Second {
				t.Errorf("%s %s，坏了 %v 才开", e.subject, e.severity, e.at.Sub(broke))
			}
		}
		if sent := r.sent(); len(sent) != 1 {
			t.Errorf("三台一起的事应合成一条通知，发了 %d 条", len(sent))
		}
	})
}

// 关掉「集群底层」：不开新的；已经开着的照常走到恢复
func TestPlatform_DetectorOff(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, _ := platformRig(t, "edge-1")
		w.podsDown["cp-2"] = time.Now().Add(5 * time.Second)
		r.run(3*time.Minute, tenSeconds)
		r.must(r.db.NotifyDetector.Set(t.Context(), string(model.DetectorPlatformHealth), false, time.Now()))
		r.restart(20 * time.Second) // 开关启动时读
		w.podsDown["cp-3"] = time.Now()
		r.run(12*time.Minute, tenSeconds) // 超过恢复要等的 10 分钟
		if got := r.subjectsOf(r.transitions(aiops.TransitionCreated)); got != "_cluster/node/cp-2" {
			t.Errorf("开了 %s", got)
		}
		if back := r.transitions(aiops.TransitionRecoveryStarted); len(back) != 0 {
			t.Errorf("还没好就进了恢复：%+v", back)
		}
		w.podsDown = map[string]time.Time{}
		r.run(12*time.Minute, tenSeconds)
		if back := r.transitions(aiops.TransitionRecoveryStarted); len(back) != 1 {
			t.Errorf("好了之后：%+v", back)
		}
	})
}

// 节点已经有一起在进行：底层的不正常并进同一起
func TestPlatform_NodeAlreadyHasIncident(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, c := platformRig(t, "edge-1")
		// 节点先不就绪（现有的那一起），回来后 Pod 网络一直不通：还是那一起，证据里多一条
		c.downNodes["cp-2"] = time.Now()
		r.run(4*time.Minute, tenSeconds)
		delete(c.downNodes, "cp-2")
		w.podsDown["cp-2"] = time.Now()
		r.run(8*time.Minute, tenSeconds)
		var ids []string
		for _, e := range r.transitions(aiops.TransitionCreated) {
			if e.subject == "_cluster/node/cp-2" {
				ids = append(ids, e.transition.IncidentID)
			}
		}
		if len(ids) != 1 {
			t.Fatalf("同一台节点开了 %d 起", len(ids))
		}
		if e := r.evidence(ids[0]); !strings.Contains(e, "node_down not_ready") || !strings.Contains(e, "pod_network pods_unreachable") {
			t.Errorf("证据：\n%s", e)
		}
	})
}

// 节点那一起早就开着（盘慢了二十分钟），之后一批入口同时打不开：归不到节点那一组了，照平时归成「同时发生」的一组，不能哪一组都不进；
// 盘才慢了几分钟时照旧归到节点那一组
func TestPlatform_UnreachableLongAfterNode(t *testing.T) {
	for slowFor, kind := range map[time.Duration]string{20 * time.Minute: model.CoGroupKindSimultaneous, 5 * time.Minute: model.CoGroupKindNode} {
		inSyncTest(t, func(t *testing.T) {
			r, w, _ := platformRig(t, "edge-1")
			w.diskSlow["cp-2"] = time.Now()
			r.run(slowFor, tenSeconds)
			for _, h := range []string{"a", "b", "c", "d"} {
				r.unreachable("shop/service/checkout", h+".example.com")
			}
			for _, e := range r.transitions(aiops.TransitionCreated) {
				if hold := r.engine.CoGroupHold(e.transition.IncidentID); e.transition.Detector != nil && (hold.GroupID == "" || hold.Kind != kind) {
					t.Errorf("盘慢了 %v：归到 %+v，应是 %s", slowFor, hold, kind)
				}
			}
		})
	}
}

// 一台节点盘慢、Pod 网络也断了：入口背后的 Pod 不在这台上也归过来（盘慢排在前面，不能把网络断了遮住）
func TestPlatform_UnreachableWhenNodeHasBoth(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, _ := platformRig(t, "edge-1")
		w.diskSlow["edge-3"], w.podsDown["edge-3"] = time.Now(), time.Now()
		r.run(4*time.Minute, tenSeconds)
		r.unreachable("shop/service/checkout", "a.example.com")
		created := r.transitions(aiops.TransitionCreated)
		last := created[len(created)-1]
		if hold := r.engine.CoGroupHold(last.transition.IncidentID); hold.Kind != model.CoGroupKindNode {
			t.Errorf("归到 %+v", hold)
		}
	})
}

// 每台都在大量丢包、平时没有过：页面上点名，但不开事件、不发通知
func TestPlatform_PacketDropsOpenNothing(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, _ := platformRig(t, "cp-1")
		w.drops = []metrics.DropReason{{Reason: metrics.DropPolicyDenied, Protocols: []string{"TCP"}, Count: 90000}}
		r.run(15*time.Minute, tenSeconds)
		if got := r.transitions(aiops.TransitionCreated); len(got) != 0 || len(r.sent()) != 0 {
			t.Errorf("开了 %v，发了 %d 条", r.subjectsOf(got), len(r.sent()))
		}
		if d := r.platform.View("east").Drops; d == nil || d.Tone != model.ToneWarn {
			t.Errorf("页面上没有点名：%+v", d)
		}
	})
}
