// Package webui 网页：构建时导成静态文件、编进主控，由主控自己给。
//
// 对外一个入口 NewPageHandler：页面文件经 fs.FS 传入（正式的是 Embedded()，测试给假的）。它管
// 按地址找页面（带参数的见 params.go）、旧地址跳转（redirects.go）、缓存与找不到时回什么；
// WithSecurityHeaders（headers.go）给整个端口的每个响应加上固定的几个响应头。
//
// 文件由 atlhyper_web/scripts/pack-pages.mjs 从 next build 的产物整理到 dist/：文字类的事先压好（.gz），图片与字体原样。
package webui

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
)

type pageHandler struct {
	site    *site
	version []byte
}

// NewPageHandler 按地址给网页；version 是主控的版本（与网页构建时写进去的是同一个）。
// pages 为 nil = 这个主控没有编进页面，打开哪个地址都说明这件事
func NewPageHandler(pages fs.FS, version string) (http.Handler, error) {
	body, err := json.Marshal(map[string]string{"version": version})
	if err != nil {
		return nil, err
	}
	h := &pageHandler{version: body}
	if pages != nil {
		if h.site, err = loadSite(pages); err != nil {
			return nil, fmt.Errorf("编进来的页面用不了: %w", err)
		}
	}
	return h, nil
}

const withoutPagesText = "这个主控没有带页面：编译时没有把页面放进来（go build -tags webui）。接口照常。\n"

func (h *pageHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		plainText(w, http.StatusMethodNotAllowed, "Method Not Allowed\n")
		return
	}
	if r.URL.Path == "/web-version" {
		h.serveVersion(w)
		return
	}
	if h.site == nil {
		plainText(w, http.StatusNotFound, withoutPagesText)
		return
	}
	path, ok := parsePath(r.URL.EscapedPath())
	if !ok {
		h.notFound(w, r, nil)
		return
	}
	if to := redirectTarget(path, r.URL.RawQuery); to != "" {
		http.Redirect(w, r, to, http.StatusPermanentRedirect)
		return
	}
	found := h.site.find(path.segments, strings.Contains(r.Header.Get("Accept"), "text/html"))
	if found == nil {
		h.notFound(w, r, path.segments)
		return
	}
	found.serve(w, r, http.StatusOK)
}

// serveVersion 现在提供网页的是哪一版：开着的旧网页认不出回应时来问，不一样就该刷新了
func (h *pageHandler) serveVersion(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(h.version)
}

// notFound 找不到：网页地址给 404 那一页；页面自己要的文件（换版之后旧网页来要旧文件）给一句话，不给一整页 HTML
func (h *pageHandler) notFound(w http.ResponseWriter, r *http.Request, segments []string) {
	if len(segments) > 0 && segments[0] == buildDir {
		plainText(w, http.StatusNotFound, "Not Found\n")
		return
	}
	h.site.notFound.serve(w, r, http.StatusNotFound)
}

func plainText(w http.ResponseWriter, status int, text string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(text))
}

// escapeSegment 地址里的一段：只留字母、数字与 - . _ ~，其余全写成 %XX。
// 页面里填参数用的也是它（见 params.go）：剩下的这几种字符在 HTML、内联脚本里的字符串、RSC 数据三处都没有别的意思
func escapeSegment(decoded string) string {
	return strings.ReplaceAll(url.QueryEscape(decoded), "+", "%20")
}
