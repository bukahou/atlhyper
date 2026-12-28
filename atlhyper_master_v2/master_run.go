// master_run.go 启动各个后台部分，与按次序停止它们。

package atlhyper_master_v2

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"AtlHyper/atlhyper_master_v2/config"
)

// Run 运行 Master
func (m *Master) Run(ctx context.Context) error {
	// 启动 Store
	if err := m.store.Start(); err != nil {
		return fmt.Errorf("failed to start store: %w", err)
	}

	// 启动 CommandBus
	if err := m.bus.Start(); err != nil {
		return fmt.Errorf("failed to start commandbus: %w", err)
	}

	// 启动 EventPersistService
	if err := m.eventPersist.Start(); err != nil {
		return fmt.Errorf("failed to start event persist: %w", err)
	}

	// 启动通知模块（管道恢复状态 + 心跳与 K8s 事件两个轮询来源）；先于 AIOps 引擎，事件变化一发布就有人接
	if err := m.alertManager.Start(); err != nil {
		return fmt.Errorf("failed to start alert manager: %w", err)
	}

	// 启动 AIOps 引擎
	if m.aiopsEngine != nil {
		if err := m.aiopsEngine.Start(ctx); err != nil {
			return fmt.Errorf("failed to start aiops engine: %w", err)
		}
		// 重启前还在等（或排队、查到一半）的自动调查接着定：须在引擎放回组之后、告警条件开始判断之前
		m.aiopsEnricher.ResumeAutoInvestigations(ctx)
	}

	// 方案：接着处理重启前没做完的，开始观察循环
	m.planner.Start()
	m.profileHints.Start()
	// 告警条件：从没关闭的条件事件接着管，开始每 30 秒的判断（在引擎启动之后）
	if err := m.conditions.Start(); err != nil {
		return fmt.Errorf("failed to start alert conditions: %w", err)
	}
	// 容量：启动后等一会儿算第一次
	m.capacity.Start()
	// 错误合并：每分钟刷新在线集群，每小时清理过了保留期的
	m.errorGroups.Start()
	// 按小时的统计：读回存着的，等一会儿再在后台接着备
	m.hourStats.Start(ctx)
	// 每次发布之后有没有变差：每分钟看一遍，结果写回那条发布
	m.releaseWatch.Start(ctx)

	// 只增不减的数据按保留期定期清理（随 ctx 结束）
	go runRetention(ctx, m.retentionJobs)

	// 执行结果没记下来的指令（重启丢了队列、结果写不进历史）记为结果未知，随 ctx 结束
	go m.lostResults.RunLostResultSweep(ctx)

	// 读回记下的服务名对应：须在开始收快照之前
	m.serviceWorkloads.Start(ctx)

	// 代码来源：读回镜像标注（读不回时照样启动，没读回的摘要会重读一次），开始后台任务（随 ctx 结束）
	if err := m.imageMeta.Load(ctx); err != nil {
		log.Warn("读回镜像标注失败，之后按需重读", "err", err)
	}
	go m.codeRefresher.Run(ctx)

	// 启动 AgentSDK
	if err := m.agentSDK.Start(); err != nil {
		return fmt.Errorf("failed to start agentsdk: %w", err)
	}

	// 启动 MCP 入口（未启用时跳过）：在网关之前，健康检查一能回就已经在监听
	if m.mcpEntry != nil {
		if err := m.mcpEntry.Start(); err != nil {
			return fmt.Errorf("failed to start mcp entry: %w", err)
		}
	}

	// 外部登录在后台取上游的发现文档：取不到只是暂时用不了它，不影响启动与健康检查
	if m.externalLogin != nil {
		m.externalLogin.Start()
	}

	// 本地账号：后台定时清掉过期的计数、设定码
	m.localAccounts.Start()

	// 启动 Gateway
	if err := m.gateway.Start(); err != nil {
		return fmt.Errorf("failed to start gateway: %w", err)
	}

	// 自己的剖析端口（未配置时只记一句）
	if err := m.selfProfile.Start(); err != nil {
		return err
	}

	log.Info("Master 启动成功",
		"gateway_port", config.GlobalConfig.Server.GatewayPort,
		"agentsdk_port", config.GlobalConfig.Server.AgentSDKPort,
		"mcp_port", config.GlobalConfig.MCP.Port,
	)

	// 等待退出信号
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	// 优雅停止
	log.Info("正在关闭...")
	return m.Stop()
}

// Stop 停止 Master
func (m *Master) Stop() error {
	if err := m.selfProfile.Stop(); err != nil {
		log.Error("停止剖析端口失败", "err", err)
	}

	// 停止 MCP 入口与 Gateway：互不相干，一起停（各自要等进行中的请求收尾）
	var entries sync.WaitGroup
	if m.mcpEntry != nil {
		entries.Go(func() {
			if err := m.mcpEntry.Stop(); err != nil {
				log.Error("停止 MCP 入口失败", "err", err)
			}
		})
	}
	entries.Go(func() {
		if err := m.gateway.Stop(); err != nil {
			log.Error("停止 Gateway 失败", "err", err)
		}
	})
	entries.Wait()
	if m.externalLogin != nil {
		m.externalLogin.Stop()
	}
	m.localAccounts.Stop()

	// 停止 AgentSDK：在 Gateway 之后，页面还在等的查询要靠它收结果
	if err := m.agentSDK.Stop(); err != nil {
		log.Error("停止 AgentSDK 失败", "err", err)
	}
	// 收下的快照处理完（检测、事件落库要用到后面才停的那几样），不再有新的变化进引擎
	m.processor.Stop()
	// 不再收快照之后，把服务名对应最后写一次库
	m.serviceWorkloads.Stop()

	// 按事件变化的流向从上游停到下游（各自等进行中的那一轮结束）：
	// 告警条件、错误合并往引擎送事件变化 → 引擎 → 引擎的订阅者（后台分析、复盘）与方案。
	// 下游先停的话，停机那几秒里进入恢复的事件补不上复盘记录、分析交回的建议落到已停的方案服务上
	m.conditions.Stop()
	m.capacity.Stop()
	m.errorGroups.Stop()
	m.hourStats.Stop()
	m.releaseWatch.Stop()
	if m.aiopsEngine != nil {
		if err := m.aiopsEngine.Stop(); err != nil {
			log.Error("停止 AIOps 引擎失败", "err", err)
		}
	}
	m.aiopsEnricher.Stop() // 关调查的入口、取消进行中的调查并限时等它们退出（在停方案服务与关库之前）
	m.postmortems.Stop()
	m.profileHints.Stop() // 先停建议，再停方案服务（建议落到方案服务上）
	m.planner.Stop()

	// 停止通知模块（两个轮询来源与管道）
	m.alertManager.Stop()

	// 停止 EventPersistService
	if err := m.eventPersist.Stop(); err != nil {
		log.Error("停止事件持久化服务失败", "err", err)
	}

	// 停止 CommandBus
	if err := m.bus.Stop(); err != nil {
		log.Error("停止 CommandBus 失败", "err", err)
	}

	// 停止 Store
	if err := m.store.Stop(); err != nil {
		log.Error("停止 Store 失败", "err", err)
	}

	// 关闭数据库（复发日志在引擎停止之后关：停机前最后一次补写还要删日志）
	if m.recurJournal != nil {
		if err := m.recurJournal.Close(); err != nil {
			log.Error("关闭复发日志库失败", "err", err)
		}
	}
	if err := m.database.Close(); err != nil {
		log.Error("关闭数据库失败", "err", err)
	}

	// 最后关 OpenTelemetry：把停止前产生的链路发完（采集器连不上时最多等 telemetryShutdownTimeout：一起换版时采集器也正停着）
	shutdownCtx, cancel := context.WithTimeout(context.Background(), telemetryShutdownTimeout)
	defer cancel()
	if err := m.telemetry.Shutdown(shutdownCtx); err != nil {
		log.Warn("关闭 OpenTelemetry 导出失败", "err", err)
	}

	log.Info("Master 已停止")
	return nil
}

// telemetryShutdownTimeout 停止时等链路发完的上限
const telemetryShutdownTimeout = 2 * time.Second
