// Package agentproto 主控 ↔ 代理之间的协议版本。两端共用这一份常量：
// 代理每个请求都带版本头；主控只接受「下限 ≤ 版本 ≤ 主控自己的版本」，其余明确拒绝（⛔ 不按零值继续处理），
// 拒绝时回 426 与下面的 Rejection，代理按 Code 认，⛔ 不比文案。
//
// 版本加一：快照 / 心跳 / 指令 / 结果的形状有主控必须依赖的变化时。主控的下限之后抬到新版本，
// 只为更旧版本留的兼容分支就可以删掉。
// 主控只认不高于自己的版本：加一的那次发布要先换主控（旧代理仍在下限之上，照常收）；
// 先换了代理的，新代理会被旧主控以 CodeTooNew 拒收，按退避等到主控换上。
package agentproto

import "strconv"

const (
	// Header 协议版本头
	Header = "X-AtlHyper-Protocol"
	// Version 当前协议版本
	Version = 1
)

// HeaderValue 请求里写的版本头取值
func HeaderValue() string { return strconv.Itoa(Version) }

// Parse 读版本头：不带、不是十进制正整数时 ok 为假
func Parse(value string) (version int, ok bool) {
	v, err := strconv.Atoi(value)
	if err != nil || v <= 0 || strconv.Itoa(v) != value {
		return 0, false
	}
	return v, true
}

// 主控拒绝代理请求的错误码（Rejection.Code）
const (
	// CodeMissing 没带版本头，或读不懂
	CodeMissing = "agent_protocol_missing"
	// CodeTooOld 低于主控接受的下限：要升级代理
	CodeTooOld = "agent_protocol_too_old"
	// CodeTooNew 高于主控自己的版本：要先升级主控
	CodeTooNew = "agent_protocol_too_new"
)

// Rejection 主控因协议版本拒绝时的响应体（HTTP 426）
type Rejection struct {
	Code          string `json:"code"`
	Error         string `json:"error"`         // 给人看的说明；程序按 Code 判断
	AgentVersion  int    `json:"agentVersion"`  // 代理带的版本；没带或读不懂为 0
	MinVersion    int    `json:"minVersion"`    // 主控接受的下限
	MasterVersion int    `json:"masterVersion"` // 主控自己的版本（接受的上限）
}
