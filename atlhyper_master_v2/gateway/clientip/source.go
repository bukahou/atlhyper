package clientip

import (
	"net/http"
	"net/netip"
)

// Source 地址 → 按来源计数用的键：IPv4 按单个地址，IPv6 按 /64（一个用户的网络通常就是一段 /64，里面的地址随便换，按单个地址计等于没有）。
// 认不出时是空串。按来源限次、本地账号按来源锁都用它：⛔ 规则只写在这里
func Source(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return ""
	}
	if ip = ip.Unmap().WithZone(""); ip.Is4() {
		return ip.String()
	}
	network, err := ip.Prefix(64)
	if err != nil {
		return ""
	}
	return network.String()
}

// RateKey 这个请求按来源限次时算在哪个键上。
//
// ⚠️ 认不准是谁时，几个人会共用一个键、一起用一份额度：没配 trustedHeader 或请求里没有它时是入口代理的地址（主控启动时会说），
// 对端不是 IP（如 unix 套接字）时是对端的原文。限次宁可算在一起也不能不算；按来源锁账号则相反，认不准就不锁（见 auth/localaccounts）
func RateKey(r *http.Request, trustedHeader string) string {
	address := FromRequest(r, trustedHeader)
	if source := Source(address); source != "" {
		return source
	}
	return address
}
