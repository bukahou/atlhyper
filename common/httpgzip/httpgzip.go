// Package httpgzip 给 HTTP 回应按需压缩：浏览器收 gzip、内容是文字、不太小、不是流式回答。
package httpgzip

import (
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// minBytes 小于这么多字节的不压（省不了多少）
const minBytes = 1024

// writers 压缩器一个要几百 KB，用完留着给下一个回应
var writers = sync.Pool{New: func() any { return gzip.NewWriter(nil) }}

// Accepts 这个请求收不收 gzip
func Accepts(r *http.Request) bool {
	for _, offer := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(offer), ";")
		if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			continue
		}
		q, given := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q=")
		weight, err := strconv.ParseFloat(q, 64)
		return !given || err != nil || weight > 0
	}
	return false
}

// Handler 给 next 的回应按需压缩；已经带着 Content-Encoding 的（事先压好的文件）原样发
func Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || !Accepts(r) {
			next.ServeHTTP(w, r)
			return
		}
		cw := &responseWriter{ResponseWriter: w}
		next.ServeHTTP(cw, r)
		// 处理函数中途 panic 时走不到这里：不收尾，连接照样断开，浏览器知道没收全
		cw.finish()
	})
}

type decision int

const (
	undecided decision = iota // 头还没发，内容攒在 held 里
	plain                     // 原样发
	compressed
)

type responseWriter struct {
	http.ResponseWriter
	decision decision
	status   int
	held     []byte
	gz       *gzip.Writer
}

// Unwrap 让 http.ResponseController 拿到底层连接（流式回答逐块续写超时）
func (w *responseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *responseWriter) WriteHeader(status int) {
	if w.decision != undecided || w.status != 0 || status < http.StatusOK {
		w.ResponseWriter.WriteHeader(status) // 1xx 不是最后的回应；写第二次的由标准库去报
		return
	}
	w.status = status
	h := w.Header()
	noBody := status == http.StatusNoContent || status == http.StatusNotModified
	short := false
	if n, err := strconv.Atoi(h.Get("Content-Length")); err == nil {
		short = n < minBytes
	}
	if ct := h.Get("Content-Type"); noBody || short || h.Get("Content-Encoding") != "" || ct != "" && !isText(ct) {
		w.sendPlain()
	}
}

func (w *responseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	switch w.decision {
	case plain:
		return w.ResponseWriter.Write(p)
	case compressed:
		return w.gz.Write(p)
	}
	w.held = append(w.held, p...)
	if len(w.held) < minBytes {
		return len(p), nil
	}
	return len(p), w.release()
}

// FlushError 处理函数要求现在就发出去：不再等攒够
func (w *responseWriter) FlushError() error {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if w.decision == undecided {
		if err := w.release(); err != nil {
			return err
		}
	}
	if w.decision == compressed {
		if err := w.gz.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// Flush 满足 http.Flusher
func (w *responseWriter) Flush() { _ = w.FlushError() }

// release 定下压不压，把攒着的发出去
func (w *responseWriter) release() error {
	h := w.Header()
	if h.Get("Content-Type") == "" {
		h.Set("Content-Type", http.DetectContentType(w.held)) // 压过之后标准库就看不出是什么了
	}
	if !isText(h.Get("Content-Type")) {
		return w.sendPlain()
	}
	w.decision = compressed
	h.Set("Content-Encoding", "gzip")
	h.Add("Vary", "Accept-Encoding")
	h.Del("Content-Length")
	w.ResponseWriter.WriteHeader(w.status)
	w.gz = writers.Get().(*gzip.Writer)
	w.gz.Reset(w.ResponseWriter)
	held := w.held
	w.held = nil
	_, err := w.gz.Write(held)
	return err
}

func (w *responseWriter) sendPlain() error {
	w.decision = plain
	w.ResponseWriter.WriteHeader(w.status)
	if len(w.held) == 0 {
		return nil
	}
	held := w.held
	w.held = nil
	_, err := w.ResponseWriter.Write(held)
	return err
}

func (w *responseWriter) finish() {
	switch {
	case w.decision == compressed:
		_ = w.gz.Close() // 写不出去 = 浏览器已经断开
		writers.Put(w.gz)
	case w.decision == undecided && w.status != 0:
		_ = w.sendPlain()
	}
}

// isText 值得压的：文字与 JSON；流式回答不压（压缩会把几句攒成一块再发）
func isText(contentType string) bool {
	if strings.HasPrefix(contentType, "text/event-stream") {
		return false
	}
	return strings.HasPrefix(contentType, "text/") || strings.Contains(contentType, "json")
}
