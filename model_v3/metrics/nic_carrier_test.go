package metrics

import (
	"testing"
	"time"
)

func TestPhysicalNIC(t *testing.T) {
	for _, n := range []string{"eth0", "eno1", "enp5s0", "end0", "enx001122334455", "wlan0", "wlp3s0", "p2p1", "em1", "ib0"} {
		if !PhysicalNIC(n) {
			t.Errorf("%s 是物理网卡", n)
		}
	}
	for _, n := range []string{"", "lo", "lxc1a2b3c", "lxc_health", "veth12ab", "cilium_host", "cilium_net", "cali123", "cni0", "flannel.1", "docker0", "br-9f2", "br0",
		"virbr0", "tunl0", "tun0", "tap0", "vxlan.calico", "eth0.100", "bond0", "wg0", "tailscale0", "kube-ipvs0", "dummy0"} {
		if PhysicalNIC(n) {
			t.Errorf("%s 不是物理网卡", n)
		}
	}
}

func TestCarrierDrop_Loose(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 51, 0, 0, time.UTC)
	if d := (CarrierDrop{At: at, After: at.Add(-15 * time.Second)}); d.Loose() || !d.Time().Equal(at) {
		t.Errorf("隔一次采样，时刻够准：%v", d.Time())
	}
	if d := (CarrierDrop{At: at, After: at.Add(-5 * time.Minute)}); !d.Loose() || !d.Time().Equal(at.Add(-5*time.Minute)) {
		t.Errorf("隔了 5 分钟才又采到，只知道在这一段里、从起点算：%v", d.Time())
	}
}

func TestNetworkCarrier_PartialFrom(t *testing.T) {
	now := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	c := &NetworkCarrier{WindowSeconds: 86400, From: now.Add(-24*time.Hour + 15*time.Second)}
	if got := c.PartialFrom(now); got != nil {
		t.Errorf("从起点就有数：%v", got)
	}
	c.From = now.Add(-2 * time.Hour)
	if got := c.PartialFrom(now); got == nil || !got.Equal(c.From) {
		t.Errorf("两小时前才有数：%v", got)
	}
}

func TestNetworkCarrier_DropsWithin(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	drop := func(m int) CarrierDrop {
		return CarrierDrop{At: at.Add(time.Duration(m) * time.Minute), After: at.Add(time.Duration(m)*time.Minute - 15*time.Second), Times: 1}
	}
	c := &NetworkCarrier{Recent: []CarrierDrop{drop(0), drop(30), drop(60)}}
	if got := c.DropsWithin(at.Add(10*time.Minute), at.Add(60*time.Minute)); len(got) != 2 || !got[0].At.Equal(at.Add(30*time.Minute)) {
		t.Errorf("只留时间段里的：%+v", got)
	}
	if got := c.LastDrop(); got == nil || !got.At.Equal(at.Add(time.Hour)) {
		t.Errorf("最近一次是最后一条：%+v", got)
	}
	var unknown *NetworkCarrier
	if unknown.LastDrop() != nil || unknown.DropsWithin(at, at.Add(time.Hour)) != nil {
		t.Error("不知道时没有记录可列")
	}
}
