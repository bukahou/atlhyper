// Package selfprofile Master 自己的剖析端口：只开 net/http/pprof 的几个地址，给 Agent 按需抓取（S3，AtlHyper 自己先接入）。
//
// 单独一个端口、单独一个路由表（不挂在默认的 DefaultServeMux 上，也不经网关）：
// 剖析里有函数名与代码结构，只该让集群内的 Agent 连到（网络策略只放 Agent），⛔ 不对外暴露。
package selfprofile

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/pprof"
	"time"

	"AtlHyper/common/logger"
)

var log = logger.Module("SelfProfile")

// Server 剖析端口
type Server struct {
	port int
	srv  *http.Server
}

// NewSelfProfileServer port <= 0 表示不开
func NewSelfProfileServer(port int) *Server {
	return &Server{port: port}
}

// Handler 只有 /debug/pprof/ 下的地址
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index) // heap、goroutine 等按名字取的剖析
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	return mux
}

// Start 端口监听不上就启动失败（⛔ 不装作开着）；port <= 0 时只记一句没开
func (s *Server) Start() error {
	if s.port <= 0 {
		log.Info("剖析端口未开启（MASTER_PPROF_PORT 未配置）")
		return nil
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", s.port))
	if err != nil {
		return fmt.Errorf("剖析端口 %d 监听失败: %w", s.port, err)
	}
	// CPU 剖析最长 30 秒（model_v3/command.ProfileCPUSeconds），写超时留余量
	s.srv = &http.Server{Handler: Handler(), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 45 * time.Second}
	go func() {
		if err := s.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("剖析端口退出", "err", err)
		}
	}()
	log.Info("剖析端口已开启", "port", s.port)
	return nil
}

// Stop 关闭端口（没开时无动作）
func (s *Server) Stop() error {
	if s.srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.srv.Shutdown(ctx)
}
