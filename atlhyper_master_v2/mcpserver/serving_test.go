package mcpserver

import (
	"errors"
	"net/http"
	"testing"
	"time"
)

// 监听状态（主控的健康检查看它）：启动前与停止后不在监听；监听意外结束（Serve 返回错误）后也不算在监听
func TestServer_Serving(t *testing.T) {
	s := &Server{cfg: Config{Port: 0, CallTimeout: time.Second}, handler: http.NotFoundHandler()}
	if s.Serving() {
		t.Fatal("启动前不在监听")
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	if !s.Serving() {
		t.Fatal("启动后在监听")
	}
	s.serveEnded(errors.New("accept: too many open files"))
	if s.Serving() {
		t.Error("监听意外结束后不算在监听")
	}
	if err := s.Stop(); err != nil {
		t.Fatal(err)
	}
	if s.Serving() {
		t.Error("停止后不在监听")
	}
}
