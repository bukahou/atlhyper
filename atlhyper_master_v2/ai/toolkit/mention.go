package toolkit

import "strings"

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
