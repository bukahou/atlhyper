package atlhyper_agent_v2

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"AtlHyper/atlhyper_agent_v2/config"
	"AtlHyper/common/httpserve"
)

// Run 运行 Agent
//
// 启动调度器后阻塞等待退出信号 (SIGINT/SIGTERM)。
// 收到信号后优雅停止调度器。
//
// 参数:
//   - ctx: 上下文，可用于外部取消
//
// 返回:
//   - error: 调度器停止时的错误
func (a *Agent) Run(ctx context.Context) error {
	if err := a.scheduler.Start(ctx); err != nil {
		return err
	}

	if a.memory != nil {
		go a.memory.Run(ctx)
	}
	a.startSelfChecks(ctx)
	go a.environment.Run(ctx)

	// 健康检查服务：先确认端口监听成功，失败即启动失败（不留一个探针永远连不上的进程）
	healthAddr := config.GlobalConfig.Agent.HealthAddr
	healthSrv := &http.Server{Addr: healthAddr, Handler: a.healthHandler(), ReadHeaderTimeout: 5 * time.Second}
	if err := httpserve.Start(healthSrv, func(err error) { log.Error("健康检查服务器异常", "err", err) }); err != nil {
		a.scheduler.Stop()
		return fmt.Errorf("健康检查服务: %w", err)
	}

	log.Info("Station 启动成功", "healthAddr", healthAddr)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Info("正在关闭...")

	// 先停调度器（等各循环退出，进行中的查询不再用 ClickHouse 连接），再关连接，最后关健康检查
	stopErr := a.scheduler.Stop()

	if a.chClient != nil {
		if err := a.chClient.Close(); err != nil {
			log.Error("关闭 ClickHouse 连接失败", "err", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := healthSrv.Shutdown(shutdownCtx); err != nil {
		log.Error("关闭健康检查服务器失败", "err", err)
	}
	return stopErr
}
