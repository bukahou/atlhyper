package apm

// span_peer.go 调用一侧的段调的是谁

import (
	"net"
)

// SpanPeerOf 调用一侧的段调的是谁（埋点写明的服务名、被调方的主机与端口）；不是调用一侧、或两样都没写时为 nil。
// 被调服务以链路里它下一段的服务为准，见 AttachPeerServices
func SpanPeerOf(kind string, attrs map[string]string) *SpanPeer {
	if kind != SpanKindClient {
		return nil
	}
	p := &SpanPeer{Service: AttrPeerService.From(attrs), Address: AttrServerAddress.From(attrs)}
	if port := AttrServerPort.From(attrs); p.Address != "" && port != "" {
		p.Address = net.JoinHostPort(p.Address, port)
	}
	if *p == (SpanPeer{}) {
		return nil
	}
	return p
}

// AttachPeerServices 调用一侧的段：被调服务取这条链路里它下一段所属的服务（与自己不同的那个）；
// 下一段不在链路里时保留埋点写明的
func AttachPeerServices(spans []Span) {
	byParent := make(map[string][]int, len(spans))
	for i := range spans {
		byParent[spans[i].ParentSpanId] = append(byParent[spans[i].ParentSpanId], i)
	}
	for i := range spans {
		s := &spans[i]
		if s.SpanKind != SpanKindClient {
			continue
		}
		for _, k := range byParent[s.SpanId] {
			if c := spans[k]; c.SpanId != s.SpanId && c.ServiceName != "" && !sameService(s, &c) {
				if s.Peer == nil {
					s.Peer = &SpanPeer{}
				}
				s.Peer.Service = c.ServiceName
				break
			}
		}
	}
}

// sameService 两段是不是同一个服务的。只比名字的话，另一个命名空间里、或外面的机器上同名的那个会当成自己
func sameService(a, b *Span) bool {
	return a.ServiceName == b.ServiceName && a.Resource.NamespaceName == b.Resource.NamespaceName && (a.Resource.MachineName == "") == (b.Resource.MachineName == "")
}
