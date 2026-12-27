package webui

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"slices"
	"strings"
)

const policyHeader = "Content-Security-Policy"

// toastStyles 提示条的库（sonner）自己往页面里加的一段样式，是写死在库里的；它先加一个空的再填内容，所以是两个指纹。
// 升级这个库要跟着改（atlhyper_web/scripts/toast-styles.test.ts 核对）
const toastStyles = "'sha256-47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=' 'sha256-StEaX+se6YS7pqjzrzMIA0KaX9zF/8zAhvQXZAe5epY='"

// basePolicy 内容安全策略：不许别的站把页面嵌进去、不许插件内容、<base> 只能指本站、图片只加载本站的、
// 脚本只向本站发请求、样式与脚本只用本站的文件。网页另加上自己那几段内联脚本的指纹（pagePolicy，接在最后的 script-src 后面），
// ⛔ 不放开所有内联脚本、内联样式与 eval：别处混进来的就不起作用
const basePolicy = "frame-ancestors 'none'; object-src 'none'; base-uri 'self'; img-src 'self' data: blob:; connect-src 'self'; style-src 'self' " + toastStyles + "; script-src 'self'"

// WithSecurityHeaders 每个响应（网页、静态文件、接口）都带上固定的几个头。除内容安全策略外：
// 内容按声明的类型解、离开本站时不带来源地址；用过 HTTPS 之后半年内只走 HTTPS（只管本域名，不管子域名；浏览器不理会 HTTP 响应里的这一条）
func WithSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set(policyHeader, basePolicy)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Strict-Transport-Security", "max-age=15552000")
		next.ServeHTTP(w, r)
	})
}

// pagePolicy 一页的内容安全策略：这几段内联脚本能跑
func pagePolicy(scripts []string) string {
	var b strings.Builder
	b.WriteString(basePolicy)
	var seen []string
	for _, script := range scripts {
		if slices.Contains(seen, script) {
			continue
		}
		seen = append(seen, script)
		sum := sha256.Sum256([]byte(script))
		b.WriteString(" 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'")
	}
	return b.String()
}

var errUnclosedScript = errors.New("有一段脚本没有收尾")

// inlineScripts 网页里没有 src 的脚本，每段的内容。只读构建出来的页面（React 写内联脚本时会把里面的 </script 转义），不是通用的 HTML 解析
func inlineScripts(html string) ([]string, error) {
	var found []string
	for {
		_, rest, more := strings.Cut(html, "<script")
		if !more {
			return found, nil
		}
		attrs, rest, ok := strings.Cut(rest, ">")
		content, rest, closed := strings.Cut(rest, "</script>")
		if !ok || !closed {
			return nil, errUnclosedScript
		}
		if !strings.Contains(attrs, " src=") {
			found = append(found, content)
		}
		html = rest
	}
}
