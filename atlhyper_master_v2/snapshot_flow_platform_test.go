package atlhyper_master_v2

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

const tenSeconds = 10 * time.Second

// expectOneIncident 只开了一起，对象、严重度对，从坏到开、到通知各不超过给定的时长
func expectOneIncident(t *testing.T, r *flowRig, broke time.Time, subject, severity string, opened, told time.Duration) aiops.IncidentTransition {
	t.Helper()
	created := r.transitions(aiops.TransitionCreated)
	if got := r.subjectsOf(created); got != subject {
		t.Fatalf("开了 [%s]，应只有 [%s]", got, subject)
	}
	first := created[0]
	if took := first.at.Sub(broke); took > opened {
		t.Errorf("坏了 %v 才开，应在 %v 之内", took, opened)
	}
	if first.severity != severity {
		t.Errorf("严重度 %s，应为 %s", first.severity, severity)
	}
	sent := r.sent()
	if len(sent) == 0 || sent[0].at.Sub(broke) > told {
		t.Errorf("应在 %v 之内通知：%v", told, sent)
	}
	t.Logf("坏了 %v 开出 %s（%s），%v 通知", first.at.Sub(broke), subject, first.severity, sent[0].at.Sub(broke))
	return first.transition
}

// 情形：一台的 Pod 网络自己乱了，etcd 正常，那台上的 DNS Pod 也不答。
// 开一起，说的是那台、Pod 网络这一层，DNS 写进它的证据；通知只有一条；好了之后按平时的规则恢复
func TestPlatformReplay_OneNodePodNetwork(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, _ := platformRig(t, "edge-1")
		broke := time.Now().Add(5 * time.Second)
		w.podsDown["cp-1"], w.dnsDown["cp-1"] = broke, broke
		r.run(4*time.Minute, tenSeconds)
		tr := expectOneIncident(t, r, broke, "_cluster/node/cp-1", "high", 100*time.Second, 3*time.Minute)
		if got := tr.EpisodeStartedAt.Sub(broke); got < 0 || got > 30*time.Second {
			t.Errorf("开始时间写成坏了之后 %v", got)
		}
		evidence := r.evidence(tr.IncidentID)
		for _, want := range []string{"pod_network pods_unreachable：从 edge-1 连不上 cp-1 上的 Pod", "节点本身是通的", "cluster_dns dns_on_bad_node：DNS 的 Pod coredns-rs0-0 不答"} {
			if !strings.Contains(evidence, want) {
				t.Errorf("证据里没有「%s」：\n%s", want, evidence)
			}
		}
		if sent := r.sent(); len(sent) != 1 || !strings.Contains(sent[0].detail.(string), "cp-1") || !strings.Contains(sent[0].detail.(string), "Pod 网络不通") {
			t.Errorf("通知：%v", sent)
		}
		w.podsDown, w.dnsDown = map[string]time.Time{}, map[string]time.Time{}
		r.run(12*time.Minute, tenSeconds)
		if back := r.transitions(aiops.TransitionRecoveryStarted); len(back) != 1 || back[0].transition.SubjectGone {
			t.Errorf("恢复：%+v", back)
		}
	})
}

// 情形：三台记错了 cp-3 的网卡地址，从它们那里连 cp-3 上的 Pod 全不通。
// Agent 在其中一台上看得到、说的是 cp-3；在没受影响的那几台上什么也看不到（这份检查从一台往外看，盖不到）
func TestPlatformReplay_WrongAddressOfOneNode(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, _ := platformRig(t, "cp-1")
		broke := time.Now().Add(5 * time.Second)
		w.podsDown["cp-3"] = broke
		r.run(4*time.Minute, tenSeconds)
		expectOneIncident(t, r, broke, "_cluster/node/cp-3", "high", 100*time.Second, 3*time.Minute)
	})
	inSyncTest(t, func(t *testing.T) {
		r, _, _ := platformRig(t, "edge-2") // 从这台连 cp-3 是通的
		r.run(4*time.Minute, tenSeconds)
		if got := r.transitions(aiops.TransitionCreated); len(got) != 0 {
			t.Errorf("开了 %v", r.subjectsOf(got))
		}
	})
}

// 情形：cp-1 的盘写入卡了 7.8 秒，接着 etcd 跟着不答，三台控制面收不到跨节点流量，十六个入口打不开。
// 归成一组，代表是 cp-1，它的证据里第一条就是磁盘；通知一条，不是十几条。
// 采集器给了刷写时，卡的是刷写、写入平均看着照旧，结果一样，只是说的是刷写
func TestPlatformReplay_DiskThenEtcdThenNetwork(t *testing.T) {
	for measure, flushed := range map[string]bool{"写入平均要 7.8 秒（最近 5 分钟平均）": false, "刷写平均要 7.8 秒（最近 1 分钟平均）": true} {
		t.Run(measure, func(t *testing.T) { replayDiskThenEtcdThenNetwork(t, flushed, measure) })
	}
}

func replayDiskThenEtcdThenNetwork(t *testing.T, flushed bool, measure string) {
	inSyncTest(t, func(t *testing.T) {
		r, w, _ := platformRig(t, "edge-1")
		if w.flushed = flushed; flushed {
			r.run(3*time.Minute, tenSeconds)
		}
		broke := time.Now().Add(5 * time.Second)
		w.diskSlow["cp-1"], w.etcdDown["cp-1"] = broke, broke.Add(10*time.Second)
		for _, n := range []string{"cp-1", "cp-2", "cp-3"} {
			w.podsDown[n] = broke.Add(40 * time.Second)
		}
		for _, n := range []string{"cp-2", "cp-3"} {
			w.etcdDown[n] = broke.Add(40 * time.Second)
		}
		r.run(150*time.Second, tenSeconds)
		for i := range 16 {
			r.unreachable("shop/service/checkout", string(rune('a'+i))+".example.com")
		}
		r.run(5*time.Minute, tenSeconds)

		created := r.transitions(aiops.TransitionCreated)
		var lead aiops.IncidentTransition
		for _, e := range created {
			if e.subject == "_cluster/node/cp-1" {
				lead = e.transition
				t.Logf("坏了 %v 开出 %s（%s）", e.at.Sub(broke), e.subject, e.severity)
				if took := e.at.Sub(broke); took > 2*time.Minute {
					t.Errorf("坏了 %v 才开", took)
				}
			}
		}
		if len(created) != 3+16 || lead.IncidentID == "" {
			t.Fatalf("开了 %s", r.subjectsOf(created))
		}
		for _, e := range created {
			if hold := r.engine.CoGroupHold(e.transition.IncidentID); hold.GroupID != lead.IncidentID || hold.Kind != model.CoGroupKindNode {
				t.Errorf("%s 归到 %+v，应归到 cp-1 那一起", e.subject, hold)
			}
		}
		evidence := r.evidence(lead.IncidentID)
		if !strings.HasPrefix(evidence, "disk_slow write_stalled：cp-1 的 sda "+measure) || !strings.Contains(evidence, "etcd etcd_failed：") {
			t.Errorf("cp-1 的证据：\n%s", evidence)
		}
		sent := r.sent()
		for _, s := range sent {
			t.Logf("坏了 %v 通知：%s", s.at.Sub(broke), strings.SplitN(s.detail.(string), "\n", 2)[0])
		}
		if len(sent) == 0 || len(sent) > 2 || !strings.Contains(sent[len(sent)-1].detail.(string), "cp-1") {
			t.Errorf("发了 %d 条通知", len(sent))
		}
	})
}

// 几个入口先打不开（已经自成一组），一会儿之后才判出是一台节点的 Pod 网络断了：改归到节点那一组
func TestPlatform_AdoptsEarlierUnreachable(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, _ := platformRig(t, "edge-1")
		w.podsDown["edge-3"] = time.Now().Add(5 * time.Second) // 入口背后的 Pod 不在这台上
		r.run(30*time.Second, tenSeconds)
		for _, h := range []string{"a.example.com", "b.example.com", "c.example.com"} {
			r.unreachable("shop/service/checkout", h)
		}
		r.run(3*time.Minute, tenSeconds)
		var lead string
		for _, e := range r.transitions(aiops.TransitionCreated) {
			if e.subject == "_cluster/node/edge-3" {
				lead = e.transition.IncidentID
			}
		}
		for _, e := range r.transitions(aiops.TransitionCreated) {
			if hold := r.engine.CoGroupHold(e.transition.IncidentID); lead == "" || hold.GroupID != lead {
				t.Errorf("%s 归到 %q，应归到 %q", e.subject, hold.GroupID, lead)
			}
		}
		for _, s := range r.sent() {
			if strings.Contains(s.detail.(string), "恢复") {
				t.Errorf("改归到别的组不是恢复：%s", s.detail)
			}
		}
	})
}

// 每周重启路由器的维护时段里断的：开成计划内的，不通知；时段里好了就按计划内收尾
func TestPlatform_MaintenanceWindow(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, _ := platformRig(t, "edge-1")
		begins := time.Now().UTC().Truncate(time.Second)
		ends := begins.Add(30 * time.Minute)
		r.must(r.db.MaintenanceWindows.Create(t.Context(), &database.MaintenanceWindow{Name: "路由器重启", ClusterID: "east", Kind: database.MaintenanceOnce,
			StartsAt: &begins, EndsAt: &ends, TimeZone: "UTC", Enabled: true, CreatedBy: "alice"}, 100))
		w.podsDown["cp-2"] = time.Now().Add(30 * time.Second)
		r.run(5*time.Minute, tenSeconds)
		w.podsDown = map[string]time.Time{}
		r.run(12*time.Minute, tenSeconds)
		created := r.transitions(aiops.TransitionCreated)
		if len(created) != 1 || created[0].transition.Expected == nil {
			t.Fatalf("应开一起计划内的：%+v", created)
		}
		if sent := r.sent(); len(sent) != 0 {
			t.Errorf("发了通知：%v", sent)
		}
	})
}

// 主控重启、Agent 报来的轮数接着：还是同一起，不另开
func TestPlatform_MasterRestart(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, _ := platformRig(t, "edge-1")
		w.podsDown["cp-2"] = time.Now().Add(5 * time.Second)
		r.run(4*time.Minute, tenSeconds)
		r.restart(20 * time.Second)
		r.run(4*time.Minute, tenSeconds)
		if got := r.transitions(aiops.TransitionCreated); len(got) != 1 {
			t.Errorf("开了 %s", r.subjectsOf(got))
		}
		if back := r.transitions(aiops.TransitionRecoveryStarted); len(back) != 0 {
			t.Errorf("没好却进了恢复：%+v", back)
		}
	})
}

// 节点正常重启、滚动更新、Agent 刚启动、旧版 Agent 不带这一段：都不因为底层检查多开事件
func TestPlatform_NoFalseAlarms(t *testing.T) {
	inSyncTest(t, func(t *testing.T) {
		r, w, c := platformRig(t, "edge-1")
		// 节点重启：先不就绪，回来后 Pod 过两分钟才都起来
		down := time.Now()
		c.downNodes["edge-3"], w.podsDown["edge-3"] = down, down
		r.run(3*time.Minute, tenSeconds)
		delete(c.downNodes, "edge-3")
		r.run(2*time.Minute, tenSeconds)
		delete(w.podsDown, "edge-3")
		r.run(15*time.Minute, tenSeconds)
		created := r.transitions(aiops.TransitionCreated)
		if got := r.subjectsOf(created); got != "_cluster/node/edge-3" {
			t.Fatalf("开了 %s", got)
		}
		if e := r.evidence(created[0].transition.IncidentID); strings.Contains(e, "pod_network") {
			t.Errorf("节点重启写成了 Pod 网络不通：%s", e)
		}
		// 之后换成旧版 Agent：不带这一段，出过的事不再出，也不开新的
		attach := c.extra
		c.extra = func(snap *cluster.ClusterSnapshot, now time.Time) { attach(snap, now); snap.Platform = nil }
		w.podsDown["cp-2"], w.diskSlow["cp-1"] = time.Now(), time.Now()
		r.run(10*time.Minute, tenSeconds)
		if got := r.transitions(aiops.TransitionCreated); len(got) != 1 {
			t.Errorf("旧版 Agent 的快照开出了 %s", r.subjectsOf(got))
		}
	})
}
