package handlertest

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Get 调一次只读的处理函数，返回响应体；不是 200 就算失败
func Get(t *testing.T, h http.HandlerFunc, target string) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status = %d: %s", target, rec.Code, rec.Body)
	}
	return rec.Body.Bytes()
}

// Fptr 取地址：可以没有的数
func Fptr(v float64) *float64 { return &v }
