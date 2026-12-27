package webui

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxSegmentBytes 地址里一段（解码后）最长多少字节。最长的是链路里的服务名与 K8s 对象名，都不超过 255 个字符
const maxSegmentBytes = 1024

// pagePath 拆开的地址
type pagePath struct {
	segments []string // 各段，已解码；"/" 没有段
	tidy     bool     // 写法规矩：没有连着的斜杠、不以斜杠结尾
}

// String 规矩的写法。各段重新编码，开头只有一条斜杠：拿去跳转时只能在本站里
func (p pagePath) String() string { return joinPath(p.segments) }

func joinPath(segments []string) string {
	escaped := make([]string, len(segments))
	for i, s := range segments {
		escaped[i] = escapeSegment(s)
	}
	return "/" + strings.Join(escaped, "/")
}

// parsePath 拆开请求的地址（没解码的写法：名字里的 %2F 不能当成分段的斜杠）。
// 有一段不可能是名字时 ok 为 false：编码写坏、不是 UTF-8、有控制字符、太长、是 . 或 ..
func parsePath(escaped string) (p pagePath, ok bool) {
	raw := strings.Split(strings.TrimPrefix(escaped, "/"), "/")
	p.tidy = strings.HasPrefix(escaped, "/")
	for i, part := range raw {
		if part == "" {
			p.tidy = p.tidy && i == 0 && len(raw) == 1 // 只有 "/" 本身可以是空的
			continue
		}
		segment, err := url.PathUnescape(part)
		if err != nil || !isName(segment) {
			return pagePath{}, false
		}
		p.segments = append(p.segments, segment)
	}
	return p, true
}

func isName(s string) bool {
	return s != "." && s != ".." && len(s) <= maxSegmentBytes && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}
