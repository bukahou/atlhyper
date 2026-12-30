package samenode

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

// fakeKernel 一台机器的网卡与路由表，照各种网络插件真的样子写
type fakeKernel struct {
	routes []route
	cards  []link
	fails  error
}

func (k fakeKernel) routeTo(address netip.Addr) (route, error) {
	if k.fails != nil {
		return route{}, k.fails
	}
	best := route{}
	for _, r := range k.routes { // 最长的那一段算数
		if r.covers.Contains(address) && (!best.covers.IsValid() || r.covers.Bits() > best.covers.Bits()) {
			best = r
		}
	}
	return best, nil
}

func (k fakeKernel) link(index uint32) (link, error) {
	for _, l := range k.cards {
		if l.index == index {
			return l, nil
		}
	}
	return link{}, errors.New("没有这一张")
}

func (k fakeKernel) links() ([]link, error) { return k.cards, nil }

func on(link uint32, prefix string) route {
	return route{covers: netip.MustParsePrefix(prefix), link: link}
}

func via(link uint32, prefix, gateway string, own ...string) route {
	r := on(link, prefix)
	r.gateway = netip.MustParseAddr(gateway)
	for _, a := range own {
		r.own = append(r.own, netip.MustParseAddr(a))
	}
	return r
}

func machine(address string) route {
	return route{covers: netip.PrefixFrom(netip.MustParseAddr(address), netip.MustParseAddr(address).BitLen()), local: true}
}

var physical = link{index: 2, name: "eth0"}

// commonRoutes 每台机器都有的：自己的地址、同一个局域网、别处
func commonRoutes(more ...route) []route {
	return append([]route{machine("192.0.2.10"), on(2, "192.0.2.0/24"), via(2, "0.0.0.0/0", "192.0.2.1", "192.0.2.10")}, more...)
}

func TestFind_InEveryNetwork(t *testing.T) {
	const thisPod, otherNodesPod = "10.42.0.7", "10.42.1.9"
	for name, c := range map[string]struct {
		kernel fakeKernel
		wants  map[string]Where // 每一种另外都要认得出：自己的地址算，局域网里的、别处的不算
	}{
		"flannel": {fakeKernel{
			routes: commonRoutes(on(5, "10.42.0.0/24"), via(4, "10.42.1.0/24", "10.42.1.0", "10.42.0.0")),
			cards: []link{physical, {index: 4, name: "flannel.1", kind: "vxlan"}, {index: 5, name: "cni0", kind: "bridge"},
				{index: 6, name: "veth1", kind: "veth", peer: 2, master: 5}, {index: 7, name: "veth2", kind: "veth", peer: 2, master: 5}},
		}, map[string]Where{thisPod: APod, otherNodesPod: Elsewhere}},
		"Calico、AWS、Azure、kind": {fakeKernel{
			routes: commonRoutes(on(5, "10.42.0.7/32"), via(4, "10.42.1.0/24", "10.42.1.0", "10.42.0.1")),
			cards:  []link{physical, {index: 4, name: "vxlan.calico", kind: "vxlan"}, {index: 5, name: "cali1", kind: "veth", peer: 3}},
		}, map[string]Where{thisPod: APod, otherNodesPod: Elsewhere}},
		"Cilium，直接路由": {fakeKernel{
			routes: commonRoutes(via(8, "10.42.0.0/24", "10.42.0.207", "10.42.0.207"), via(2, "10.42.1.0/24", "192.0.2.11", "192.0.2.10")),
			cards:  []link{physical, {index: 7, name: "cilium_net", kind: "veth", peer: 8}, {index: 8, name: "cilium_host", kind: "veth", peer: 7}, {index: 10, name: "lxc1", kind: "veth", peer: 9}},
		}, map[string]Where{thisPod: APod, otherNodesPod: Elsewhere}},
		"Cilium，隧道：别的机器上的也从 cilium_host 出去": {fakeKernel{
			routes: commonRoutes(via(8, "10.42.0.0/24", "10.42.0.207", "10.42.0.207"), via(8, "10.42.1.0/24", "10.42.0.207", "10.42.0.207")),
			cards:  []link{physical, {index: 7, name: "cilium_net", kind: "veth", peer: 8}, {index: 8, name: "cilium_host", kind: "veth", peer: 7}, {index: 9, name: "cilium_vxlan", kind: "vxlan"}},
		}, map[string]Where{thisPod: APod, otherNodesPod: Elsewhere}},
		"Cilium，每个 Pod 一条路由，netkit": {fakeKernel{
			routes: commonRoutes(on(10, "10.42.0.7/32")),
			cards:  []link{physical, {index: 10, name: "lxc1", kind: "netkit", peer: 9}},
		}, map[string]Where{thisPod: APod, otherNodesPod: Elsewhere}},
		"网桥上接着网卡：另一头是局域网": {fakeKernel{
			routes: []route{machine("192.0.2.10"), on(5, "192.0.2.0/24"), on(5, "10.42.0.0/24"), via(5, "0.0.0.0/0", "192.0.2.1", "192.0.2.10")},
			cards:  []link{{index: 2, name: "eth0", master: 5}, {index: 5, name: "br0", kind: "bridge"}, {index: 6, name: "veth1", kind: "veth", peer: 2, master: 5}},
		}, map[string]Where{thisPod: Elsewhere}},
		"网桥上接着隧道": {fakeKernel{
			routes: commonRoutes(on(5, "10.42.0.0/16")),
			cards:  []link{physical, {index: 4, name: "vxlan0", kind: "vxlan", master: 5}, {index: 5, name: "weave", kind: "bridge"}, {index: 6, name: "veth1", kind: "veth", peer: 2, master: 5}},
		}, map[string]Where{thisPod: Elsewhere, otherNodesPod: Elsewhere}},
		"空的网桥": {fakeKernel{routes: commonRoutes(on(5, "10.42.0.0/24")), cards: []link{physical, {index: 5, name: "docker0", kind: "bridge"}}},
			map[string]Where{thisPod: Elsewhere}},
		"Antrea、OVN-Kubernetes，认不出": {fakeKernel{routes: commonRoutes(on(5, "10.42.0.0/24")), cards: []link{physical, {index: 5, name: "antrea-gw0", kind: "openvswitch"}}},
			map[string]Where{thisPod: Elsewhere}},
		"macvlan、ipvlan 接出去的 Pod，与局域网分不开": {fakeKernel{routes: commonRoutes(), cards: []link{physical}},
			map[string]Where{thisPod: Elsewhere}},
		"VPN 的网卡": {fakeKernel{routes: commonRoutes(on(5, "10.42.0.0/24")), cards: []link{physical, {index: 5, name: "wg0", kind: "wireguard"}}},
			map[string]Where{thisPod: Elsewhere}},
		"某个 Pod 是 VPN 的出口，后面的机器经它转来": {fakeKernel{
			routes: commonRoutes(on(5, "10.42.0.7/32"), via(5, "10.99.0.0/16", "10.42.0.7", "192.0.2.10")),
			cards:  []link{physical, {index: 5, name: "cali1", kind: "veth", peer: 3}},
		}, map[string]Where{thisPod: APod, "10.99.0.5": Elsewhere}},
		"某个 Pod 是路由器，一大段（把它自己也包着）都经它转": {fakeKernel{
			routes: commonRoutes(on(5, "10.42.0.7/32"), via(5, "10.0.0.0/8", "10.42.0.7", "192.0.2.10")),
			cards:  []link{physical, {index: 5, name: "cali1", kind: "veth", peer: 3}},
		}, map[string]Where{thisPod: APod, "10.99.0.5": Elsewhere}},
		"编号碰巧一样的不当成两头都在这边": {fakeKernel{
			routes: commonRoutes(on(5, "10.42.0.7/32")),
			cards:  []link{physical, {index: 3, name: "cali2", kind: "veth", peer: 4}, {index: 5, name: "cali1", kind: "veth", peer: 3}},
		}, map[string]Where{thisPod: APod}},
	} {
		c.wants["192.0.2.10"], c.wants["192.0.2.30"], c.wants["203.0.113.9"] = TheMachine, Elsewhere, Elsewhere
		for address, want := range c.wants {
			got, why := Finder{c.kernel}.Find(netip.MustParseAddr(address))
			if got != want || (why != nil) != (want == Elsewhere) {
				t.Errorf("%s：%s 是 %d（%v），要 %d", name, address, got, why, want)
			}
		}
	}
}

func TestFind_WhenItCannotTell(t *testing.T) {
	full := fakeKernel{routes: []route{on(5, "::/0"), on(5, "0.0.0.0/0")}, cards: []link{{index: 5, name: "cali1", kind: "veth", peer: 3}}}
	for _, address := range []string{"fe80::1", "0.0.0.0", "::", "224.0.0.1"} {
		if got, why := (Finder{full}).Find(netip.MustParseAddr(address)); got != Elsewhere || why == nil {
			t.Errorf("%s：%d %v", address, got, why)
		}
	}
	if got, _ := (Finder{full}).Find(netip.Addr{}); got != Elsewhere {
		t.Error("没有地址的也算进来了")
	}
	if got, _ := (Finder{full}).Find(netip.MustParseAddr("::ffff:10.42.0.7")); got != APod {
		t.Error("写成 IPv6 的 IPv4 地址认不出")
	}
	broken := full
	broken.fails = errors.New("内核不答")
	if got, why := (Finder{broken}).Find(netip.MustParseAddr("10.42.0.7")); got != Elsewhere || why == nil || !strings.Contains(why.Error(), "内核不答") {
		t.Errorf("问不到时：%d %v", got, why)
	}
}
