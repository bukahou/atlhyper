package scriptswap

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 换得掉该换的、别的原样：真机上「没有跑」才说明得了是机器自己核对出来的
func TestBetween(t *testing.T) {
	master := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case scriptPath:
			if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") { // 主控对大一点的回答就是这样
				w.Header().Set("Content-Encoding", "gzip")
				packed := gzip.NewWriter(w)
				defer packed.Close()
				_, _ = io.WriteString(packed, "#!/bin/sh\necho real\n")
				return
			}
			_, _ = io.WriteString(w, "#!/bin/sh\necho real\n")
		case releasePath:
			_, _ = io.WriteString(w, "title\nversion=v2\nsignature=abc\n")
		default:
			_, _ = io.WriteString(w, "as it is, for "+r.Header.Get("Authorization"))
		}
	}))
	defer master.Close()
	get := func(url string) (int, string) {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
		req.Header.Set("Authorization", "Bearer x")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	const mark = "/tmp/mark"
	swaps := Swaps(mark, Given{ProgramRelease: []byte("program"), OlderScript: []byte("older"), OlderSign: []byte("older sign")})
	want := map[string][2]string{
		"脚本里多了一行":    {"#!/bin/sh\ntouch " + mark + "\necho real\n", "title\nversion=v2\nsignature=abc\n"},
		"说明也改过":      {"#!/bin/sh\ntouch " + mark + "\necho real\n", "title\nversion=xv2\nsignature=abc\n"},
		"没有签名":       {"#!/bin/sh\ntouch " + mark + "\necho real\n", "title\nversion=v2\n"},
		"说自己的脚本没有签过": {"#!/bin/sh\ntouch " + mark + "\necho real\n", ""},
		"拿程序的发布说明冒充": {"#!/bin/sh\ntouch " + mark + "\necho real\n", "program"},
		"更早的一版，签过名":  {"older", "older sign"},
	}
	if len(swaps) != len(want) {
		t.Fatalf("有 %d 种", len(swaps))
	}
	for _, swap := range swaps {
		at := Between(t, master.URL, swap)
		_, script := get(at + scriptPath)
		code, release := get(at + releasePath)
		if script != want[swap.Name][0] || release != want[swap.Name][1] || (code == http.StatusNotFound) != (release == "") {
			t.Errorf("%s：%q %d %q", swap.Name, script, code, release)
		}
		if _, other := get(at + "/ingest/v1/status"); !strings.HasSuffix(other, "for Bearer x") {
			t.Errorf("%s：别的也变了：%q", swap.Name, other)
		}
	}
}
