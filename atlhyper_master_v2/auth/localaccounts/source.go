package localaccounts

import (
	"context"

	"AtlHyper/atlhyper_master_v2/gateway/clientip"
)

type sourceKey struct{}

// withSource 这次请求从哪里来，给内核按来源计失败次数用（与按来源限次算在同一个键上，见 clientip.Source）。
// 认不出时是空串：内核跳过按来源的那一维，⛔ 不给一个固定值，那会让所有人共用一个键、一起被锁
func withSource(ctx context.Context, address string) context.Context {
	return context.WithValue(ctx, sourceKey{}, clientip.Source(address))
}

func sourceFrom(ctx context.Context) string {
	source, _ := ctx.Value(sourceKey{}).(string)
	return source
}
