package localaccounts

import (
	"context"
	"net/netip"
)

type sourceKey struct{}

// withSource 这次请求从哪里来，给内核按来源计失败次数用
func withSource(ctx context.Context, address string) context.Context {
	return context.WithValue(ctx, sourceKey{}, sourceOf(address))
}

func sourceFrom(ctx context.Context) string {
	source, _ := ctx.Value(sourceKey{}).(string)
	return source
}

// sourceOf 地址 → 计数的键：IPv4 按单个地址，IPv6 按 /64（一个用户的网络通常就是一段 /64，按单个地址计等于没有）。
// 认不出时是空串：内核跳过按来源的那一维，⛔ 不给一个固定值，那会让所有人共用一个键、一起被锁
func sourceOf(address string) string {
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
