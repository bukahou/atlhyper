package samenode

import (
	"net/netip"
	"testing"

	"github.com/jsimonetti/rtnetlink/v2"
	"golang.org/x/sys/unix"
)

// 内核回的几种不是「直接送到一个地址」的路由，都不算
func TestRouteFrom_Odd(t *testing.T) {
	address := netip.MustParseAddr("10.42.0.7")
	for name, m := range map[string]rtnetlink.RouteMessage{
		"丢掉的": {Type: unix.RTN_BLACKHOLE}, "分几条路走": {Type: unix.RTN_UNICAST, Attributes: rtnetlink.RouteAttributes{Multipath: []rtnetlink.NextHop{{}}}},
		"下一跳是另一种协议": {Type: unix.RTN_UNICAST, Attributes: rtnetlink.RouteAttributes{OutIface: 1, Via: &rtnetlink.RouteVia{}}},
	} {
		if got, err := routeFrom(m, address); err == nil {
			t.Errorf("%s：%+v", name, got)
		}
	}
}

// 真的问这台机器的内核：自己的地址认得出，默认路由那一头的不算
func TestFind_ThisKernel(t *testing.T) {
	for address, want := range map[string]Where{"127.0.0.1": TheMachine, "::1": TheMachine, "203.0.113.9": Elsewhere} {
		if got, why := NewFinder().Find(netip.MustParseAddr(address)); got != want {
			if address == "::1" && why != nil {
				t.Logf("这台机器没有开 IPv6：%v", why)
				continue
			}
			t.Errorf("%s：%d %v", address, got, why)
		}
	}
	cards, err := thisKernel{}.links()
	if err != nil || len(cards) == 0 {
		t.Fatalf("网卡 %v %v", cards, err)
	}
}
