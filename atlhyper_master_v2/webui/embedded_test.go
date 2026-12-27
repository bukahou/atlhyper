//go:build webui

package webui

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
)

var ownFile = regexp.MustCompile(`/_next/static/[\w./~-]+`)

// 真的编进来的那一份（go test -tags webui，要先 npm run build）：能装上；每一页用到的文件都在；带参数的页面填过之后不剩占位
func TestEmbeddedPages(t *testing.T) {
	h, err := NewPageHandler(Embedded(), "local")
	if err != nil {
		t.Fatal(err)
	}
	site := h.(*pageHandler).site
	addresses := []string{"/", "/no-such-page"}
	for file := range site.assets {
		if page, ok := strings.CutSuffix(file, ".html"); ok && page != "index" && page != "404" {
			addresses = append(addresses, "/"+page)
		}
	}
	if len(addresses) < 20 || len(site.routes) < 8 {
		t.Fatalf("只有 %d 页、%d 个带参数的页面", len(addresses), len(site.routes))
	}
	placeholders := map[string]bool{}
	for _, r := range site.routes {
		filled := make([]string, len(r.segments))
		for i, s := range r.segments {
			if filled[i] = s; isParam(s) {
				filled[i], placeholders[s] = "checkout", true
			}
		}
		address := "/" + strings.Join(filled, "/")
		if len(r.files) < 3 || r.files[""] == nil {
			t.Errorf("%s 缺页面自己要取的数据：%d 份", address, len(r.files))
		}
		addresses = append(addresses, address, address+".txt")
		for name := range r.files {
			if name != "" {
				addresses = append(addresses, address+"/"+name)
			}
		}
	}
	for _, address := range addresses {
		rec := get(t, h, address)
		if want := http.StatusOK; rec.Code != want && address != "/no-such-page" {
			t.Errorf("%s 得到 %d", address, rec.Code)
		}
		body := rec.Body.String()
		for p := range placeholders {
			if strings.Contains(body, p) {
				t.Errorf("%s 里还剩占位 %s", address, p)
			}
		}
		if strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") && !strings.Contains(rec.Header().Get(policyHeader), "'self' 'sha256-") {
			t.Errorf("%s 没有写明哪几段脚本能跑", address)
		}
		for _, file := range ownFile.FindAllString(body, -1) {
			if got := get(t, h, file); got.Code != http.StatusOK {
				t.Errorf("%s 用到的 %s 没有", address, file)
			}
		}
	}
}
