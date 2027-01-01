// Package scrub 出口兜底遮挡：交给外部模型与 MCP 客户端的文本里，公认的凭据形状就地换成带类别的占位，只计数。
//
// 替换不是判断：只就地替换，⛔ 不据此拒绝调用、不改流程、不改返回码；命中只计数（⛔ 不记原文）。
// 本包因此只导出 Text、占位与计数，没有返回 bool 的导出函数（测试核对）。
//
// 只认公认的形状（rules.go）：带账号密码的地址、连接串的密码段、Authorization 头、PEM 私钥块、JWT、
// 厂商公开文档写明的令牌开头。⛔ 不按「键名像密码」、⛔ 不按「看起来随机」认 —— 链路编号、哈希、UUID 被换掉，
// 模型就没法按编号继续查。结构那一层（按名单收窄）是主防线，这里命中说明结构那一层有洞。
//
// 本包不依赖任何业务包。
package scrub

import (
	"slices"
	"strings"
)

// PlaceholderPrefix 占位的开头：<REDACTED:类别>。提示词据此告诉模型这是系统遮挡的，不要猜原值
const PlaceholderPrefix = "<REDACTED:"

// Kind 遮挡的类别（审计、指标、页面计数按它分）
type Kind string

const (
	KindURLUserinfo Kind = "url_userinfo" // scheme://user:password@host 的密码段
	KindDSNPassword Kind = "dsn_password" // 数据库连接串的密码段
	KindAuthHeader  Kind = "auth_header"  // Authorization 头里的凭据
	KindPrivateKey  Kind = "private_key"  // PEM 私钥块
	KindJWT         Kind = "jwt"          // JWT
	KindVendorToken Kind = "vendor_token" // 厂商公开的令牌开头（含本系统自己的令牌）
)

// Kinds 全部类别（顺序即计数里的顺序）
func Kinds() []Kind {
	return []Kind{KindURLUserinfo, KindDSNPassword, KindAuthHeader, KindPrivateKey, KindJWT, KindVendorToken}
}

// Count 一类换了几处
type Count struct {
	Kind  Kind `json:"kind"`
	Count int  `json:"count"`
}

// Placeholder 某一类的占位
func Placeholder(k Kind) string { return PlaceholderPrefix + string(k) + ">" }

// Text 把 s 里公认的凭据形状换成占位；返回换完的文本与每类换了几处（没换为 nil，类别按 Kinds 的顺序）。
// 已换过的文本再过一遍不变
func Text(s string) (string, []Count) {
	if s == "" {
		return s, nil
	}
	byKind := map[Kind]int{}
	for _, r := range rules {
		var n int
		s, n = r.apply(s)
		byKind[r.kind] += n
	}
	var counts []Count
	for _, k := range Kinds() {
		if byKind[k] > 0 {
			counts = append(counts, Count{Kind: k, Count: byKind[k]})
		}
	}
	return s, counts
}

// Placeholders s 里现有的占位按类别数一遍（没有时为 nil，类别按 Kinds 的顺序）
func Placeholders(s string) []Count {
	var counts []Count
	for _, k := range Kinds() {
		if n := strings.Count(s, Placeholder(k)); n > 0 {
			counts = append(counts, Count{Kind: k, Count: n})
		}
	}
	return counts
}

// apply 按一条规则换：group = 0 换整段，否则只换那个捕获组
func (r rule) apply(s string) (string, int) {
	matches := r.pattern.FindAllStringSubmatchIndex(s, -1)
	if len(matches) == 0 {
		return s, 0
	}
	var b strings.Builder
	last, n := 0, 0
	for _, m := range matches {
		start, end := m[2*r.group], m[2*r.group+1]
		if start < 0 || start < last {
			continue
		}
		b.WriteString(s[last:start])
		b.WriteString(Placeholder(r.kind))
		last, n = end, n+1
	}
	b.WriteString(s[last:])
	return b.String(), n
}

// Merge 把几次的计数按类别合计（顺序同 Kinds）
func Merge(parts ...[]Count) []Count {
	byKind := map[Kind]int{}
	for _, p := range parts {
		for _, c := range p {
			byKind[c.Kind] += c.Count
		}
	}
	var out []Count
	for _, k := range Kinds() {
		if byKind[k] > 0 {
			out = append(out, Count{Kind: k, Count: byKind[k]})
		}
	}
	// 认不出的类别（旧数据）排在后面，按名字
	var extra []Kind
	for k := range byKind {
		if !slices.Contains(Kinds(), k) && byKind[k] > 0 {
			extra = append(extra, k)
		}
	}
	slices.Sort(extra)
	for _, k := range extra {
		out = append(out, Count{Kind: k, Count: byKind[k]})
	}
	return out
}

// Total 几次计数一共换了几处
func Total(counts []Count) int {
	n := 0
	for _, c := range counts {
		n += c.Count
	}
	return n
}
