package webui

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

// 与导出的真页面同一个样子：外部脚本、内联脚本里的 RSC 数据（JSON 字符串里再包一层 JSON），占位只出现在内联脚本里
const (
	bootScript  = `(self.__next_f=self.__next_f||[]).push([0])`
	serviceData = `self.__next_f.push([1,"0:{\"c\":[\"\",\"services\",\"__ns__\",\"__name__\"],\"f\":[[\"ns\",\"__ns__\",\"d\"],[\"name\",\"__name__\",\"d\"]]}"])`
	serviceText = `0:{"c":["","services","__ns__","__name__"],"f":[["ns","__ns__","d"],["name","__name__","d"]]}`
	serviceTree = `0:{"tree":{"name":"ns","paramKey":"__ns__","slots":{"name":"name","paramKey":"__name__"}}}`
)

func page(title string, inline ...string) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html><head><title>` + title + `</title><script src="/_next/static/chunks/a1.js" async=""></script></head><body>`)
	for _, s := range inline {
		b.WriteString("<script>" + s + "</script>")
	}
	return b.String() + "</body></html>"
}

func gz(content string) *fstest.MapFile {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = io.WriteString(w, content)
	_ = w.Close()
	return &fstest.MapFile{Data: b.Bytes()}
}

// fakePages 打包之后的样子（文字类的都是压好的 .gz）
func fakePages() fstest.MapFS {
	return fstest.MapFS{
		"index.html.gz":                                gz(page("home", bootScript)),
		"index.txt.gz":                                 gz(`0:{"c":["",""]}`),
		"404.html.gz":                                  gz(page("404", bootScript)),
		"login.html.gz":                                gz(page("login", bootScript, `self.__next_f.push([1,"login"])`)),
		"services.html.gz":                             gz(page("services", bootScript)),
		"services.txt.gz":                              gz(`0:{"c":["","services"]}`),
		"services/map.html.gz":                         gz(page("map", bootScript)),
		"services/map.txt.gz":                          gz(`0:{"c":["","services","map"]}`),
		"services/map/__next._tree.txt.gz":             gz(`0:"map tree"`),
		"services/__ns__/__name__.html.gz":             gz(page("service", bootScript, serviceData)),
		"services/__ns__/__name__.txt.gz":              gz(serviceText),
		"services/__ns__/__name__/__next._tree.txt.gz": gz(serviceTree),
		"services/__ns__/__name__/__next.$d$ns.txt.gz": gz(`0:"segment"`),
		"incidents/__id__.html.gz":                     gz(page("incident", bootScript, `self.__next_f.push([1,"__id__"])`)),
		"incidents/__id__.txt.gz":                      gz(`0:["__id__"]`),
		"_next/static/chunks/a1.js.gz":                 gz(`console.log("a1")`),
		"_next/static/media/f.woff2":                   {Data: []byte("woff2")},
		"theme-boot.js.gz":                             gz(`theme()`),
		"icon.png":                                     {Data: []byte("\x89PNG")},
		"icon.svg.gz":                                  gz(`<svg/>`),
	}
}

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	h, err := NewPageHandler(fakePages(), "v1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// ask 问一次；headers 两个一对
func ask(t *testing.T, h http.Handler, method, target string, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	for i := 0; i < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func get(t *testing.T, h http.Handler, target string, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	return ask(t, h, http.MethodGet, target, headers...)
}
