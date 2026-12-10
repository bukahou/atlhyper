package toolkit

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// mentionSlot Mention.Text 里填工具名的位置
const mentionSlot = "%s"

// Mention 说明（或结果）里对别的工具的一处引用。Tools 里在这次清单上的才点名：按 Tools 的顺序、用「 或 」连起来填进 Text 的 %s；
// 一个都不在时换成 Otherwise（不点名任何工具；空 = 这一处不说）。
// 点名别的工具一律经它、⛔ 不写死在说明里：清单按通道与权限变，写死的名字在没有它的清单里会让模型去调不存在的工具
type Mention struct {
	Tools     []string
	Text      string
	Otherwise string
}

// Render 按这次的清单渲染（offered 为 nil = 清单上一个都没有）。同一份清单每次逐字相同
func (m Mention) Render(offered func(name string) bool) string {
	var named []string
	for _, name := range m.Tools {
		if offered != nil && offered(name) {
			named = append(named, name)
		}
	}
	if len(named) == 0 {
		return m.Otherwise
	}
	return strings.Replace(m.Text, mentionSlot, strings.Join(named, " 或 "), 1)
}

// validate 定义期核对：至少引用一个别的工具，Text 里恰好一个 %s，Otherwise 里没有
func (m Mention) validate(self string) error {
	if len(m.Tools) == 0 {
		return fmt.Errorf("工具 %s 的引用没有写引用哪个工具", self)
	}
	for _, name := range m.Tools {
		if name == "" || name == self {
			return fmt.Errorf("工具 %s 的引用里的工具名 %q 不对", self, name)
		}
	}
	if strings.Count(m.Text, "%") != 1 || strings.Count(m.Text, mentionSlot) != 1 {
		return fmt.Errorf("工具 %s 的引用 %q 里要恰好一个 %s", self, m.Text, mentionSlot)
	}
	if strings.Contains(m.Otherwise, "%") {
		return fmt.Errorf("工具 %s 的引用的 Otherwise 里不能有 %%", self)
	}
	return nil
}

// renderMentions 依次渲染，接在一起
func renderMentions(ms []Mention, offered func(string) bool) string {
	var b strings.Builder
	for _, m := range ms {
		b.WriteString(m.Render(offered))
	}
	return b.String()
}

// MentionIn 结果里的一处引用：按 ctx 里这次调用方的清单（Invocation.Offered）渲染；ctx 里没有时一个都不点名
func MentionIn(ctx context.Context, m Mention) string {
	inv, ok := InvocationFrom(ctx)
	if !ok {
		return m.Render(nil)
	}
	return m.Render(inv.Offered)
}

// MentionedNames text 里作为完整记号出现的名字（按 names 的顺序，每个最多一次）：前后都不是字母、数字或下划线才算，
// 「my_query_logs」「query_logs_v2」不算 query_logs。names 由调用方从工具注册表取，⛔ 不手写词表
func MentionedNames(text string, names []string) []string {
	var out []string
	for _, name := range names {
		if name != "" && containsToken(text, name) {
			out = append(out, name)
		}
	}
	return out
}

// UnlistedMentions text 里点名了、却不在 listed（这一份清单）里的工具；names 是全部工具名（由调用方从注册表取）
func UnlistedMentions(text string, names, listed []string) []string {
	var out []string
	for _, name := range MentionedNames(text, names) {
		if !slices.Contains(listed, name) {
			out = append(out, name)
		}
	}
	return out
}

func containsToken(text, token string) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], token)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(token)
		if (start == 0 || !identByte(text[start-1])) && (end == len(text) || !identByte(text[end])) {
			return true
		}
		from = start + 1
	}
}

// identByte 标识符里的字符（ASCII 字母、数字、下划线）；多字节字符（汉字、标点）的各个字节都不是
func identByte(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}
