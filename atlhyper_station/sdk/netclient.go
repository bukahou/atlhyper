package sdk

import "context"

// NetClient 从 Agent 自己往外连：看节点、Pod、API server、DNS 连不连得上。
// 只连、不改：TCP 连上就断开，不发内容；每次调用都受 ctx 的时限约束
type NetClient interface {
	// DialTCP 建一次 TCP 连接，连上就断开
	DialTCP(ctx context.Context, address string) error
	// DialTLS 同 DialTCP，连上后把 TLS 握手做完再断开（不核对证书、不发内容）：
	// 对方是 TLS 端口时，连上就断会让它每次记一行握手失败。TCP 连上了就算连上，握手没做完不算错
	DialTLS(ctx context.Context, address string) error
	// GetAPIServer 直接向一个 API server（不走负载均衡）发 GET，返回状态码；身份与 K8s 客户端相同。
	// exclude 是跳过的检查项（/livez?exclude=…），为空不带
	GetAPIServer(ctx context.Context, address, path, exclude string) (status int, err error)
	// LookupHost 向指定的 DNS 服务器问一个完整的名字，返回答了几个地址
	LookupHost(ctx context.Context, server, name string) (answers int, err error)
}
