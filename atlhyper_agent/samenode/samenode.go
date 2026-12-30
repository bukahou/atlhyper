// Package samenode 判断一个地址是不是跑在这同一台机器上的：机器自己的，或它上面某个 Pod 的。
//
// Agent 用机器的网络，收应用数据的口开在机器的地址上，同一个局域网里谁都连得到，而 K8s 的 NetworkPolicy 管不到它。
//
// 看回去的路：内核往那个地址发，会从哪张网卡出去。能建成一条 TCP 连接，说明对方就在那条路的另一头，自称不了别的地址。
//   - 是机器自己的地址：用机器网络的 Pod，与机器上的程序。别的机器写成这个来源的包，内核当场丢掉
//   - 从一根通进容器的线直接出去：Calico、AWS、Azure、GKE、kind，每个 Pod 一根（veth 或 netkit），另一头在 Pod 里
//   - 从一个网桥出去，上面接的全是这种线：flannel（k3s 的 cni0）、kubenet。接着网卡的网桥通到外面，不算
//   - Cilium：本机的 Pod 与隧道那头别的机器上的 Pod，走的是同一张 cilium_host。两条路由的下一跳都是它自己的地址，
//     而只有本机那一段包着这个地址
//
// 别的一律不算：网卡、VLAN、隧道、VPN，与认不出的（Antrea、OVN-Kubernetes 用的 Open vSwitch，macvlan、ipvlan 接出去的 Pod）。
// 查的时候出错也不算
package samenode

import (
	"fmt"
	"net/netip"
	"slices"
)

// Where 一个地址在哪
type Where int

const (
	Elsewhere  Where = iota // 别的机器，或说不准
	TheMachine              // 这台机器自己的地址
	APod                    // 这台机器上的一个 Pod（或别的容器）
)

// Finder 问内核：路由与网卡随 Pod 起落，每次现查
type Finder struct{ kernel kernel }

// NewFinder 用这台机器（准确说是自己所在的网络空间）的内核
func NewFinder() Finder { return Finder{kernel: thisKernel{}} }

// kernel 要问内核的几样
type kernel interface {
	// routeTo 往这个地址发时用的是哪一条路由
	routeTo(netip.Addr) (route, error)
	link(index uint32) (link, error)
	links() ([]link, error)
}

// route 对上的那一条路由
type route struct {
	local   bool         // 是这台机器自己的地址
	covers  netip.Prefix // 这一条管着哪一段
	gateway netip.Addr   // 下一跳；直接送到的没有
	own     []netip.Addr // 出去的那张网卡自己的地址
	link    uint32       // 从哪张网卡出去；走几条路的为 0
}

// link 一张网卡
type link struct {
	index  uint32
	name   string
	kind   string // 内核里是哪一种：veth、netkit、bridge、vxlan……；真的网卡为空
	peer   uint32 // 一根线的另一头，或它搭在哪一张上面
	master uint32 // 接在哪个网桥上
}

// Find 这个地址在哪；是 Elsewhere 时 why 说明为什么
func (f Finder) Find(address netip.Addr) (where Where, why error) {
	address = address.Unmap()
	if !address.IsValid() || address.IsLinkLocalUnicast() || address.IsMulticast() || address.IsUnspecified() {
		return Elsewhere, fmt.Errorf("%s 不是一台机器的地址", address)
	}
	route, err := f.kernel.routeTo(address)
	switch {
	case err != nil:
		return Elsewhere, fmt.Errorf("查往 %s 的路由：%w", address, err)
	case route.local:
		return TheMachine, nil
	}
	if err := f.reachesPod(route); err != nil {
		return Elsewhere, fmt.Errorf("往 %s 的路由%w", address, err)
	}
	return APod, nil
}

// reachesPod 顺着这条路由出去，下一站就是这台机器上的一个容器。
// 从网卡出去的先认出来：局域网里谁都能来连，不为它们把所有的网卡问一遍
func (f Finder) reachesPod(r route) error {
	if r.gateway.IsValid() && !slices.Contains(r.own, r.gateway) {
		return fmt.Errorf("要经过 %s 转", r.gateway)
	}
	out, err := f.kernel.link(r.link)
	switch {
	case err != nil:
		return fmt.Errorf("从第 %d 张网卡出去，查不到它：%w", r.link, err)
	case !isWire(out) && (out.kind != bridge || r.gateway.IsValid()):
		return fmt.Errorf("从 %s 出去，不是通进容器的", out.name)
	case r.gateway.IsValid():
		if !r.covers.Contains(r.gateway) {
			return fmt.Errorf("从 %s 出去，管的是别的机器上的一段（%s）", out.name, r.covers)
		}
		return nil
	}
	links, err := f.kernel.links()
	switch {
	case err != nil:
		return fmt.Errorf("从 %s 出去，查不到别的网卡：%w", out.name, err)
	case out.kind == bridge:
		return onlyContainersOn(out, links)
	case !goesIntoContainer(out, links):
		return fmt.Errorf("从 %s 出去，两头都在这边", out.name)
	}
	return nil
}

const bridge = "bridge"

// onlyContainersOn 网桥上接着的全是通进容器的线
func onlyContainersOn(b link, links []link) error {
	ports := 0
	for _, l := range links {
		if l.master != b.index {
			continue
		}
		if !goesIntoContainer(l, links) {
			return fmt.Errorf("从网桥 %s 出去，它上面接着 %s，不全是容器", b.name, l.name)
		}
		ports++
	}
	if ports == 0 {
		return fmt.Errorf("从网桥 %s 出去，上面什么都没有接", b.name)
	}
	return nil
}

// isWire 是一根两头各一张网卡的线
func isWire(l link) bool { return l.kind == "veth" || l.kind == "netkit" }

// goesIntoContainer 一根线，另一头不在这个网络空间里。另一头的编号是它那边的，可能碰巧与这边的某一张一样，所以看是不是互相指着
func goesIntoContainer(l link, links []link) bool {
	return isWire(l) && !slices.ContainsFunc(links, func(other link) bool {
		return isWire(other) && other.index == l.peer && other.peer == l.index
	})
}
