package httpgzip

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// get 经真的 HTTP 服务问一次；不让客户端自动解压。返回回应、发来的原样正文、解开之后的正文
func get(t *testing.T, h http.HandlerFunc, acceptEncoding string) (resp *http.Response, sent, body []byte) {
	t.Helper()
	srv := httptest.NewServer(Handler(h))
	t.Cleanup(srv.Close)
	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", acceptEncoding)
	resp, err = http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if sent, err = io.ReadAll(resp.Body); err != nil {
		t.Fatal(err)
	}
	if resp.Header.Get("Content-Encoding") != "gzip" {
		return resp, sent, sent
	}
	zr, err := gzip.NewReader(bytes.NewReader(sent))
	if err != nil {
		t.Fatal(err)
	}
	if body, err = io.ReadAll(zr); err != nil {
		t.Fatal(err)
	}
	return resp, sent, body
}

func reply(contentType, body string, more ...func(http.Header)) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		for _, set := range more {
			set(w.Header())
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, body)
	}
}

// 大于 1 KiB 的文字才压；状态码与内容不变
func TestHandler_WhatIsCompressed(t *testing.T) {
	long := strings.Repeat(`{"name":"checkout"}`, 200)
	edge := strings.Repeat("x", minBytes)
	for name, c := range map[string]struct {
		handler http.HandlerFunc
		accept  string
		body    string
		gzipped bool
	}{
		"长的 JSON":      {reply("application/json", long), "gzip, deflate, br", long, true},
		"长的文字":         {reply("text/plain; charset=utf-8", long), "gzip", long, true},
		"没写类型、看内容是文字":  {reply("", long), "gzip", long, true},
		"正好到线":         {reply("application/json", edge), "gzip", edge, true},
		"短的":           {reply("application/json", edge[1:]), "gzip", edge[1:], false},
		"没有内容":         {reply("application/json", ""), "gzip", "", false},
		"浏览器不收":        {reply("application/json", long), "identity", long, false},
		"浏览器写明不要":      {reply("application/json", long), "br, gzip;q=0", long, false},
		"没写类型、看内容不是文字": {reply("", "\x00\x01\x02"+long), "gzip", "\x00\x01\x02" + long, false},
		"图片":           {reply("image/png", long), "gzip", long, false},
		"流式回答":         {reply("text/event-stream", long), "gzip", long, false},
		"已经压过的原样发，不再压一遍":   {reply("application/json", long, func(h http.Header) { h.Set("Content-Encoding", "br") }), "gzip", long, false},
		"写明了长度的，长度跟着实际发的走": {reply("application/json", long, func(h http.Header) { h.Set("Content-Length", "3800") }), "gzip", long, true},
	} {
		t.Run(name, func(t *testing.T) {
			resp, sent, body := get(t, c.handler, c.accept)
			if resp.StatusCode != http.StatusAccepted || string(body) != c.body {
				t.Errorf("状态 %d，内容 %d 字节，要 202 与 %d 字节", resp.StatusCode, len(body), len(c.body))
			}
			if got := resp.Header.Get("Content-Encoding") == "gzip"; got != c.gzipped {
				t.Errorf("压没压 = %v，要 %v", got, c.gzipped)
			}
			if c.gzipped && (resp.Header.Get("Vary") != "Accept-Encoding" || resp.ContentLength >= 0 && resp.ContentLength != int64(len(sent))) {
				t.Errorf("头不对：Vary=%q Content-Length=%d 实际 %d", resp.Header.Get("Vary"), resp.ContentLength, len(sent))
			}
		})
	}
}

// 没有正文的状态码与 HEAD：不加压缩的头
func TestHandler_NoBody(t *testing.T) {
	resp, sent, _ := get(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }, "gzip")
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Content-Encoding") != "" || len(sent) != 0 {
		t.Errorf("204 变了：%d %v %d 字节", resp.StatusCode, resp.Header, len(sent))
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodHead, "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	Handler(reply("application/json", strings.Repeat("x", 5000))).ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" {
		t.Error("HEAD 没有正文，不该写压缩的头")
	}
}

// 流式回答写一句到一句；续写超时要的底层连接照样拿得到
func TestHandler_StreamsPassThrough(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		rc := http.NewResponseController(w)
		_, _ = io.WriteString(w, "data: first\n\n")
		if err := errors.Join(rc.SetWriteDeadline(time.Now().Add(time.Minute)), rc.Flush()); err != nil {
			t.Errorf("流式回答要用的两样拿不到：%v", err)
		}
		<-release
		_, _ = io.WriteString(w, "data: last\n\n")
	})))
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	first := make([]byte, 64)
	n, err := resp.Body.Read(first)
	close(release)
	if err != nil || string(first[:n]) != "data: first\n\n" {
		t.Errorf("第一句没有当场到：%q %v", first[:n], err)
	}
}

// 不是流式回答也边写边冲的：冲的那一刻就发出去，内容照样对
func TestHandler_FlushBeforeThreshold(t *testing.T) {
	resp, _, body := get(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"a":`)
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		_, _ = io.WriteString(w, `1}`)
	}, "gzip")
	if resp.StatusCode != http.StatusOK || string(body) != `{"a":1}` {
		t.Errorf("得到 %d %q", resp.StatusCode, body)
	}
}

// 处理到一半出错中断：连接断开，⛔ 不补成一份看起来完整的回应
func TestHandler_AbortIsNotACompleteReply(t *testing.T) {
	srv := httptest.NewUnstartedServer(Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, strings.Repeat("x", 5000))
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	})))
	srv.Start()
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if _, err := io.ReadAll(resp.Body); err == nil {
		t.Error("中断的回应读到底了，浏览器会当成完整的")
	}
}
