// Package podintake 采集器的部件 pod_intake：收本节点上的应用送来的链路、日志、指标（OTLP，gRPC 与 HTTP）。
//
// 协议那一层全是官方的接收器（otlpreceiver）做的，这里多三样：
//   - gate.go  — 只收这台机器上来的：别处来的刚连上就断开，一个字节都不读
//   - stamp.go — 每份资源写上是哪个 Pod 送来的，Station 才认得出
//   - receiver.go — 把两样接上官方的接收器
package podintake
