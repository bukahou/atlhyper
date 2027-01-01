package platformhealth

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

const (
	diskRow  = model.PlatformRowDiskWrite
	etcdRow  = model.PlatformRowEtcd
	dnsRow   = model.PlatformRowDNS
	critical = model.PlatformRiskCritical
	coredns  = "kube-system/deployment/coredns"
)

// 磁盘：平时快的盘过 100 毫秒满 2 分钟是「高」，过 1 秒满 1 分钟是「严重」；不到时长只写在看
func TestDisk(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.step(4)
	l.disks["node-1/sda"] = 180
	l.expect(l.step(4)) // 过线 90 秒
	if r := l.expectRow(diskRow, model.ToneWarn, model.PlatformDiskPending); r.Text.Params["device"] != "sda" {
		t.Errorf("%+v", r)
	}
	l.expect(l.step(1), fault(node("node-1"), aiops.PlatformWriteSlow, high))
	if r := l.expectRow(diskRow, model.ToneCrit, model.PlatformDiskSlow); r.Text.Params["node"] != "node-1" || r.Text.Params["ms"] != 180.0 {
		t.Errorf("%+v", r)
	}
	l.disks["node-1/sda"] = 7798
	l.step(2)
	got := l.step(1)
	l.expect(got, fault(node("node-1"), aiops.PlatformWriteStalled, critical))
	if got[0].Detail != "node-1 的 sda 写入平均要 7.8 秒（最近 5 分钟平均）" {
		t.Error(got[0].Detail)
	}
	l.disks["node-1/sda"] = 0.4
	l.expect(l.step(1))
}

// 平时就慢的盘（机械盘）几百毫秒不算；没见过它平时多快的（Master 刚启动就已经卡着）只看「严重」那条线
func TestDisk_NotKnownToBeFast(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2")
	l.disks["node-2/sda"] = 48
	l.step(6)
	l.disks["node-2/sda"] = 400
	l.expect(l.step(10))
	l.expectRow(diskRow, model.ToneOK, model.PlatformDiskOK)
	l.disks["node-2/sda"] = 1500
	l.expect(l.step(3), fault(node("node-2"), aiops.PlatformWriteStalled, critical))

	fresh := newLab(t, "node-1", "node-1", "node-2")
	fresh.disks["node-1/sda"] = 7798
	fresh.expect(fresh.step(3), fault(node("node-1"), aiops.PlatformWriteStalled, critical))
}

// 写得太少的盘不判；同一份读数随几份快照重复送来只算一次；读数断了重新计时；没有节点指标说不知道
func TestDisk_Readings(t *testing.T) {
	l := newLab(t, "node-1", "node-1")
	idle := func() *cluster.ClusterSnapshot {
		snap := l.snapshot()
		for i := range snap.OTel.MetricsNodes[0].Disks {
			snap.OTel.MetricsNodes[0].Disks[i].WriteIOPS = 0.1
			snap.OTel.MetricsNodes[0].Disks[i].AwaitWriteMs = 5000
		}
		return snap
	}
	for range 5 {
		l.now = l.now.Add(30 * time.Second)
		l.expect(l.tracker.Observe("c", idle(), nil, l.now))
	}
	l.expectRow(diskRow, model.ToneOK, model.PlatformDiskIdle)

	l = newLab(t, "node-1", "node-1")
	l.disks["node-1/sda"] = 5000
	same := l.snapshot()
	for range 12 {
		l.now = l.now.Add(10 * time.Second)
		same.FetchedAt = l.now
		l.expect(l.tracker.Observe("c", same, nil, l.now))
	}

	l = newLab(t, "node-1", "node-1")
	l.disks["node-1/sda"] = 5000
	l.step(2)
	l.now = l.now.Add(5 * time.Minute)
	l.expect(l.step(1))

	bare := l.snapshot()
	bare.OTel = nil
	l.tracker.Observe("c", bare, nil, l.now)
	l.expectRow(diskRow, model.ToneUnknown, model.PlatformDiskNoData)
}

// etcd：一台不答、答得慢、API server 自己连不上，分开说，挂在那台节点上；多数台一起是严重
func TestEtcd(t *testing.T) {
	bad := cluster.EndpointCheck{ErrorType: cluster.EndpointErrorBadAnswer, LatencyMs: 2000}
	for name, c := range map[string]struct {
		answer       cluster.EndpointCheck
		reason, code string
	}{
		"API server 说 etcd 没过": {bad, aiops.PlatformEtcdFailed, model.PlatformEtcdFailed},
		"慢但没断":                 {answeredBefore(cluster.EndpointCheck{OK: true, LatencyMs: 1500}), aiops.PlatformEtcdSlow, model.PlatformEtcdSlow},
		"API server 连不上":       {answeredBefore(timeout), aiops.PlatformAPIUnreachable, model.PlatformEtcdAPIUnreachable},
		"别的检查没过":               {answeredBefore(cluster.EndpointCheck{ErrorType: cluster.EndpointErrorUnhealthy}), aiops.PlatformAPIUnhealthy, model.PlatformEtcdAPIUnhealthy},
	} {
		l := newLab(t, "node-4", "node-1", "node-2", "node-3", "node-4")
		l.etcd["node-2"] = c.answer
		l.expect(l.step(2))
		l.expectRow(etcdRow, model.ToneWarn, model.PlatformEtcdPending)
		t.Log(name)
		l.expect(l.step(1), fault(node("node-2"), c.reason, high))
		if r := l.expectRow(etcdRow, model.ToneCrit, c.code); r.Subject != node("node-2") {
			t.Errorf("%s：%+v", name, r)
		}
	}
	l := newLab(t, "node-4", "node-1", "node-2", "node-3", "node-4")
	l.etcd["node-1"], l.etcd["node-3"] = bad, bad
	l.expect(l.step(3), fault(node("node-1"), aiops.PlatformEtcdFailed, critical), fault(node("node-3"), aiops.PlatformEtcdFailed, critical))
	l.expectRow(etcdRow, model.ToneCrit, model.PlatformEtcdMajority)
}

// etcd 说不准的：没权限、从来没答过、那台节点正不就绪，都不开
func TestEtcd_NotJudged(t *testing.T) {
	l := newLab(t, "node-1", "node-1", "node-2", "node-3")
	forbidden := cluster.EndpointCheck{ErrorType: cluster.EndpointErrorForbidden}
	for _, n := range l.nodes {
		l.etcd[n] = forbidden
	}
	l.expect(l.step(5))
	l.expectRow(etcdRow, model.ToneUnknown, model.PlatformEtcdForbidden)
	for _, n := range l.nodes {
		l.etcd[n] = timeout
	}
	l.expect(l.step(5))
	l.expectRow(etcdRow, model.ToneUnknown, model.PlatformEtcdNeverAnswered)

	l = newLab(t, "node-1", "node-1", "node-2", "node-3")
	l.etcd["node-2"], l.away["node-2"] = answeredBefore(timeout), true
	l.expect(l.step(5))
	l.expectRow(etcdRow, model.ToneWarn, model.PlatformEtcdNodeDown)

	l = newLab(t, "node-1", "node-1")
	snap := l.snapshot()
	snap.Platform.Etcd, snap.Platform.DNS, snap.Platform.EtcdSkip, snap.Platform.DNSSkip = nil, nil, cluster.PlatformSkipNoEndpoints, cluster.PlatformSkipNoClusterDomain
	l.expect(l.tracker.Observe("c", snap, nil, l.now))
	l.expectRow(etcdRow, model.ToneUnknown, model.PlatformEtcdNoEndpoints)
	l.expectRow(dnsRow, model.ToneUnknown, model.PlatformDNSNoDomain)
}

// etcd 出事时节点列表也会采不到：不因此当成节点不在、把 etcd 的事放过
func TestEtcd_WhenNodeListIsGone(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.etcd["node-1"] = answeredBefore(timeout)
	l.step(2)
	l.now = l.now.Add(30 * time.Second)
	snap := l.snapshot()
	snap.Nodes, snap.Pods = nil, nil
	l.expect(l.tracker.Observe("c", snap, nil, l.now), fault(node("node-1"), aiops.PlatformAPIUnreachable, high))
}

// DNS：一个 Pod 不答是「中」，全不答是「严重」，只有 Service 地址不答是「高」；挂在 DNS 的工作负载上
func TestDNS(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.dns["coredns-node-1"] = answeredBefore(timeout)
	l.expect(l.step(2))
	l.expectRow(dnsRow, model.ToneWarn, model.PlatformDNSPending)
	l.expect(l.step(1), fault(coredns, aiops.PlatformDNSOnePod, model.PlatformRiskMedium))
	if r := l.expectRow(dnsRow, model.ToneWarn, model.PlatformDNSOnePod); r.Text.Params["target"] != "coredns-node-1" || r.Text.Params["total"] != 2 || r.Subject != coredns {
		t.Errorf("%+v", r)
	}
	l.dns["coredns-node-2"], l.dns["service"] = answeredBefore(timeout), answeredBefore(timeout)
	l.expect(l.step(3), fault(coredns, aiops.PlatformDNSAll, critical))
	l.expectRow(dnsRow, model.ToneCrit, model.PlatformDNSAll)

	l = newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.dns["service"] = answeredBefore(timeout)
	l.expect(l.step(3), fault(coredns, aiops.PlatformDNSService, high))
	l.expectRow(dnsRow, model.ToneCrit, model.PlatformDNSService)
}

// 答得出、只是慢：说答得很慢，不说全都不答；全都慢是「高」，一部分慢是「中」；一个不答、另一个慢时没有一个是好的，也是「高」
func TestDNS_Slow(t *testing.T) {
	slow := answeredBefore(cluster.EndpointCheck{OK: true, LatencyMs: 1200})
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	for _, k := range dnsTargets() {
		l.dns[k] = slow
	}
	got := l.step(3)
	l.expect(got, fault(coredns, aiops.PlatformDNSSlow, high))
	if got[0].Detail != "集群 DNS 的 2 个 Pod 都答得很慢，最近一次 1.2 秒" {
		t.Error(got[0].Detail)
	}
	if r := l.expectRow(dnsRow, model.ToneCrit, model.PlatformDNSSlow); r.Text.Params["ms"] != 1200.0 {
		t.Errorf("%+v", r)
	}

	l = newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.dns["coredns-node-2"] = slow
	l.expect(l.step(3), fault(coredns, aiops.PlatformDNSSlow, model.PlatformRiskMedium))
	if r := l.expectRow(dnsRow, model.ToneWarn, model.PlatformDNSSlow); r.Text.Params["target"] != "coredns-node-2" {
		t.Errorf("%+v", r)
	}
	l.dns["coredns-node-1"] = answeredBefore(timeout)
	l.expect(l.step(3), fault(coredns, aiops.PlatformDNSOnePod, high))
}

// 答了、但说没有集群里的名字：也是答不上来，按名字一样找不到服务
func TestDNS_WrongAnswer(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	for _, k := range dnsTargets() {
		l.dns[k] = answeredBefore(cluster.EndpointCheck{ErrorType: cluster.EndpointErrorBadAnswer, LatencyMs: 3})
	}
	got := l.step(3)
	l.expect(got, fault(coredns, aiops.PlatformDNSAll, critical))
	if got[0].Detail != "集群 DNS 全都答不上来：按名字找不到集群里的服务" {
		t.Error(got[0].Detail)
	}
}

// 不答的 DNS Pod 在 Pod 网络坏了的那台上：不另开，写进那台节点的证据
func TestDNS_OnBrokenNode(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.podsDown["node-1"], l.dns["coredns-node-1"] = true, answeredBefore(timeout)
	l.expect(l.step(3), fault(node("node-1"), aiops.PlatformDNSOnBadNode, model.PlatformRiskEvidence), fault(node("node-1"), aiops.PlatformPodsUnreachable, high))
	if r := l.expectRow(dnsRow, model.ToneWarn, model.PlatformDNSOnBadNode); r.Subject != node("node-1") {
		t.Errorf("%+v", r)
	}
}

// 从启动起谁都没答过（域名认错了、不让问）：说不知道
func TestDNS_NeverAnswered(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	for _, k := range []string{"coredns-node-1", "coredns-node-2", "service"} {
		l.dns[k] = cluster.EndpointCheck{ErrorType: cluster.EndpointErrorBadAnswer}
	}
	l.expect(l.step(6))
	l.expectRow(dnsRow, model.ToneUnknown, model.PlatformDNSNeverAnswered)
}

// 归组认哪台：盘慢的排最前，其余按先后；好了一阵之内还认
func TestNodeTroubles(t *testing.T) {
	l := newLab(t, "node-3", "node-1", "node-2", "node-3")
	l.podsDown["node-2"] = true
	l.step(4)
	l.disks["node-1/sda"] = 7798
	l.step(3)
	names := func() (out []string) {
		for _, f := range l.tracker.NodeTroubles("c", 15*time.Minute, l.now) {
			out = append(out, f.Node)
		}
		return out
	}
	if got := names(); len(got) != 2 || got[0] != "node-1" || got[1] != "node-2" {
		t.Errorf("得到 %v", got)
	}
	l.disks, l.podsDown = map[string]float64{}, map[string]bool{}
	l.step(4)
	if got := names(); len(got) != 2 {
		t.Errorf("好了之后一阵：%v", got)
	}
	l.step(40)
	if got := names(); len(got) != 0 {
		t.Errorf("好了很久：%v", got)
	}
}
