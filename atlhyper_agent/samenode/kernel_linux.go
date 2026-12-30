package samenode

import (
	"errors"
	"fmt"
	"net"
	"net/netip"

	"github.com/jsimonetti/rtnetlink/v2"
	"golang.org/x/sys/unix"
)

// thisKernel 经 netlink 问，不用任何特权
type thisKernel struct{}

func (thisKernel) routeTo(address netip.Addr) (route, error) {
	conn, err := rtnetlink.Dial(nil)
	if err != nil {
		return route{}, err
	}
	defer conn.Close()
	family := uint8(unix.AF_INET)
	if address.Is6() {
		family = unix.AF_INET6
	}
	// FIB_MATCH：要路由表里对上的那一条原样，不然只回「往这一个地址怎么走」，看不出管着哪一段（内核 4.13 起）
	found, err := conn.Route.Get(&rtnetlink.RouteMessage{Family: family, DstLength: uint8(address.BitLen()), Flags: unix.RTM_F_FIB_MATCH,
		Attributes: rtnetlink.RouteAttributes{Dst: address.AsSlice()}})
	if err != nil {
		return route{}, err
	}
	if len(found) != 1 {
		return route{}, fmt.Errorf("回了 %d 条路由", len(found))
	}
	return routeFrom(found[0], address)
}

func routeFrom(m rtnetlink.RouteMessage, address netip.Addr) (route, error) {
	switch m.Type {
	case unix.RTN_LOCAL:
		return route{local: true}, nil
	case unix.RTN_UNICAST:
	default:
		return route{}, fmt.Errorf("路由是第 %d 种，不是送到一个地址的", m.Type)
	}
	covered, err := address.Prefix(int(m.DstLength)) // 默认路由不写 Dst，长度是 0
	if err != nil {
		return route{}, err
	}
	out := route{covers: covered, link: m.Attributes.OutIface}
	switch {
	case len(m.Attributes.Multipath) > 0:
		return route{}, errors.New("分几条路走")
	case m.Attributes.Via != nil: // 下一跳是另一种协议的地址
		return route{}, errors.New("要经过别处转")
	case m.Attributes.Gateway == nil:
		return out, nil
	}
	gateway, ok := netip.AddrFromSlice(m.Attributes.Gateway)
	if !ok {
		return route{}, errors.New("下一跳读不出来")
	}
	out.gateway = gateway.Unmap()
	card, err := net.InterfaceByIndex(int(out.link))
	if err != nil {
		return route{}, err
	}
	addresses, err := card.Addrs()
	if err != nil {
		return route{}, err
	}
	for _, a := range addresses {
		if prefix, err := netip.ParsePrefix(a.String()); err == nil {
			out.own = append(out.own, prefix.Addr().Unmap())
		}
	}
	return out, nil
}

func (thisKernel) link(index uint32) (link, error) {
	conn, err := rtnetlink.Dial(nil)
	if err != nil {
		return link{}, err
	}
	defer conn.Close()
	m, err := conn.Link.Get(index)
	if err != nil {
		return link{}, err
	}
	if m.Attributes == nil {
		return link{}, errors.New("内核什么都没有说")
	}
	return linkFrom(m), nil
}

func (thisKernel) links() ([]link, error) {
	conn, err := rtnetlink.Dial(nil)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	all, err := conn.Link.List()
	if err != nil {
		return nil, err
	}
	links := make([]link, 0, len(all))
	for _, m := range all {
		if m.Attributes != nil {
			links = append(links, linkFrom(m))
		}
	}
	return links, nil
}

func linkFrom(m rtnetlink.LinkMessage) link {
	l := link{index: m.Index, name: m.Attributes.Name, peer: m.Attributes.Type} // 库里叫 Type 的是 IFLA_LINK
	if m.Attributes.Info != nil {
		l.kind = m.Attributes.Info.Kind
	}
	if m.Attributes.Master != nil {
		l.master = *m.Attributes.Master
	}
	return l
}
