package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPages_FoundByAddress(t *testing.T) {
	h := newTestHandler(t)
	for path, want := range map[string]struct {
		status            int
		contentType, says string
	}{
		"/":                              {200, "text/html; charset=utf-8", "<title>home</title>"},
		"/services":                      {200, "text/html; charset=utf-8", "<title>services</title>"},
		"/services?tab=x":                {200, "text/html; charset=utf-8", "<title>services</title>"},
		"/services/map":                  {200, "text/html; charset=utf-8", "<title>map</title>"},
		"/index.txt":                     {200, "text/plain; charset=utf-8", `0:{"c":["",""]}`},
		"/services.txt":                  {200, "text/plain; charset=utf-8", `"services"`},
		"/services/map.txt":              {200, "text/plain; charset=utf-8", `"map"`},
		"/services/map/__next._tree.txt": {200, "text/plain; charset=utf-8", "map tree"},
		"/_next/static/chunks/a1.js":     {200, "text/javascript; charset=utf-8", "a1"},
		"/_next/static/media/f.woff2":    {200, "font/woff2", "woff2"},
		"/theme-boot.js":                 {200, "text/javascript; charset=utf-8", "theme()"},
		"/icon.svg":                      {200, "image/svg+xml", "<svg/>"},
		"/icon.png":                      {200, "image/png", "PNG"},

		"/no-such-page":               {404, "text/html; charset=utf-8", "<title>404</title>"},
		"/services/shop":              {404, "text/html; charset=utf-8", "<title>404</title>"},
		"/services.html":              {404, "text/html; charset=utf-8", "<title>404</title>"}, // 页面只有一个地址
		"/index":                      {404, "text/html; charset=utf-8", "<title>404</title>"},
		"/index.html":                 {404, "text/html; charset=utf-8", "<title>404</title>"},
		"/404":                        {404, "text/html; charset=utf-8", "<title>404</title>"},
		"/services%2Fmap":             {404, "text/html; charset=utf-8", "<title>404</title>"},
		"/theme-boot.js.gz":           {404, "text/html; charset=utf-8", "<title>404</title>"},
		"/_next/static/chunks/old.js": {404, "text/plain; charset=utf-8", "Not Found"},
		"/_next/static":               {404, "text/plain; charset=utf-8", "Not Found"},
	} {
		t.Run(path, func(t *testing.T) {
			rec := get(t, h, path)
			if rec.Code != want.status || rec.Header().Get("Content-Type") != want.contentType || !strings.Contains(rec.Body.String(), want.says) {
				t.Errorf("得到 %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
			}
		})
	}
}

// 目录穿越：地址里的 ..（写成什么样都算）找不到东西，也不当成名字
func TestPages_NoTraversal(t *testing.T) {
	h := newTestHandler(t)
	for _, path := range []string{"/../webui/index.html", "/services/../../etc/passwd", "/services/shop/..", "/services/%2e%2e/%2e%2e", "/services/./checkout", "/_next/static/../../404.html"} {
		if rec := get(t, h, path); rec.Code != http.StatusNotFound {
			t.Errorf("%s 得到 %d %q", path, rec.Code, rec.Body)
		}
	}
}

func TestPages_OnlyReads(t *testing.T) {
	h := newTestHandler(t)
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions} {
		if rec := ask(t, h, method, "/services"); rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s 得到 %d %v", method, rec.Code, rec.Header())
		}
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	resp, err := http.Head(srv.URL + "/services")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("ETag") == "" {
		t.Errorf("HEAD 得到 %d %v", resp.StatusCode, resp.Header)
	}
}

// 文件名带哈希的一年不变；其余每次核对，内容没变回 304；没有的不许留着
func TestPages_Caching(t *testing.T) {
	h := newTestHandler(t)
	const forever, check, html = "public, max-age=31536000, immutable", "no-cache", "no-cache, no-transform"
	for path, want := range map[string]string{
		"/_next/static/chunks/a1.js": forever, "/_next/static/media/f.woff2": forever,
		"/": html, "/services/shop/checkout": html, "/services.txt": check, "/theme-boot.js": check, "/icon.png": check,
		"/services/shop/checkout/__next._tree.txt": check, "/_next/static/chunks/old.js": "no-store", "/no-such-page": "no-store, no-transform",
	} {
		rec := get(t, h, path)
		if got := rec.Header().Get("Cache-Control"); got != want {
			t.Errorf("%s 的缓存写法是 %q，要 %q", path, got, want)
		}
		if etag := rec.Header().Get("ETag"); (etag != "") != (want == check || want == html) {
			t.Errorf("%s 的 ETag = %q", path, etag)
		}
	}
	for _, path := range []string{"/", "/services.txt", "/icon.png", "/services/shop/checkout"} {
		first := get(t, h, path)
		etag := first.Header().Get("ETag")
		again := get(t, h, path, "If-None-Match", `"other", `+etag)
		if again.Code != http.StatusNotModified || again.Body.Len() != 0 {
			t.Errorf("%s 没变过还是回了 %d（%d 字节）", path, again.Code, again.Body.Len())
		}
		// 浏览器拿 304 的头更新存着的那一份：脚本限制少了，存着的页面就跑不起来了
		if got, want := again.Header().Get("Content-Security-Policy"), first.Header().Get("Content-Security-Policy"); got != want {
			t.Errorf("%s 的 304 上脚本限制是 %q，要 %q", path, got, want)
		}
		if stale := get(t, h, path, "If-None-Match", `W/"other"`); stale.Code != http.StatusOK {
			t.Errorf("%s 变过了却回 %d", path, stale.Code)
		}
	}
	changed := fakePages()
	changed["index.html.gz"] = gz(page("home v2", bootScript))
	h2, err := NewPageHandler(changed, "v1.2.4")
	if err != nil {
		t.Fatal(err)
	}
	if a, b := get(t, h, "/").Header().Get("ETag"), get(t, h2, "/").Header().Get("ETag"); a == b {
		t.Errorf("首页变了，ETag 没变：%s", a)
	}
	if a, b := get(t, h, "/services").Header().Get("ETag"), get(t, h2, "/services").Header().Get("ETag"); a != b {
		t.Errorf("服务页没变，ETag 变了：%s %s", a, b)
	}
}

// 事先压好的：浏览器收就直接发，不收就解开发
func TestPages_Precompressed(t *testing.T) {
	h := newTestHandler(t)
	packed := get(t, h, "/theme-boot.js", "Accept-Encoding", "gzip, br")
	if packed.Header().Get("Content-Encoding") != "gzip" || packed.Body.String() != string(fakePages()["theme-boot.js.gz"].Data) {
		t.Errorf("没有直接发压好的：%v", packed.Header())
	}
	open := get(t, h, "/theme-boot.js", "Accept-Encoding", "br")
	if open.Header().Get("Content-Encoding") != "" || open.Body.String() != "theme()" {
		t.Errorf("不收 gzip 的得到 %v %q", open.Header(), open.Body)
	}
	for _, rec := range []*httptest.ResponseRecorder{packed, open} {
		if rec.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("没有写明按 Accept-Encoding 分：%v", rec.Header())
		}
	}
	if png := get(t, h, "/icon.png", "Accept-Encoding", "gzip"); png.Header().Get("Content-Encoding") != "" || png.Header().Get("Content-Length") != "4" {
		t.Errorf("图片原样发：%v", png.Header())
	}
}

func TestWebVersion(t *testing.T) {
	for name, h := range map[string]http.Handler{"带页面": newTestHandler(t), "没带页面": withoutPages(t)} {
		rec := get(t, h, "/web-version")
		if body := strings.TrimSpace(rec.Body.String()); rec.Code != 200 || body != `{"version":"v1.2.3"}` || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("%s：%d %s %v", name, rec.Code, body, rec.Header())
		}
	}
}

func withoutPages(t *testing.T) http.Handler {
	t.Helper()
	h, err := NewPageHandler(nil, "v1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// 没编进页面的主控：哪个地址都说清楚，不是一句「找不到」
func TestWithoutPages(t *testing.T) {
	h := withoutPages(t)
	for _, path := range []string{"/", "/services/shop/checkout"} {
		rec := get(t, h, path)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "这个主控没有带页面") {
			t.Errorf("%s 得到 %d %q", path, rec.Code, rec.Body)
		}
	}
}

// 页面不全的当场说出来，不等人打开了才发现
func TestIncompletePagesAreRefused(t *testing.T) {
	for _, missing := range []string{"index.html.gz", "404.html.gz"} {
		pages := fakePages()
		delete(pages, missing)
		if _, err := NewPageHandler(pages, ""); err == nil || !strings.Contains(err.Error(), strings.TrimSuffix(missing, ".gz")) {
			t.Errorf("少了 %s：%v", missing, err)
		}
	}
	unknown := fakePages()
	unknown["thing.wasm"] = unknown["icon.png"]
	if _, err := NewPageHandler(unknown, ""); err == nil || !strings.Contains(err.Error(), "thing.wasm") {
		t.Errorf("不认得的文件类型：%v", err)
	}
	broken := fakePages()
	broken["login.html.gz"] = gz("<script>never closed")
	if _, err := NewPageHandler(broken, ""); err == nil || !strings.Contains(err.Error(), "login.html") {
		t.Errorf("没写完的页面：%v", err)
	}
}
