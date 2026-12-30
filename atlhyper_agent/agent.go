// Package agent 每台机器上的那一个程序（cmd/atlhyper_agent）：读这台机器的 CPU、内存、磁盘、网卡、温度，抓本机的 kubelet，
// 读容器的标准输出，推给 Station。里面是官方采集器的库，做哪些事由 atlhyper_station/collectorconfig 按环境变量生成的配置定。
//
// 和 atlhyper_agent_v2 不是一回事：那是 Station 的壳，查 ClickHouse、把结果送给 Master。
package agent

import (
	"context"
	"fmt"
	"runtime/debug"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/otelcol"

	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/atlhyper_station/config"
	"AtlHyper/common/buildinfo"
	"AtlHyper/common/logger"
)

var log = logger.Module("Agent")

// RunFromEnv 按环境变量跑起来，收到停止信号（SIGTERM、SIGINT）后把手里攒着的送完再退出。
// 环境变量见 atlhyper_station/config 的 agent_collector.go
func RunFromEnv(ctx context.Context) error {
	params, err := config.LoadAgentCollectorParams()
	if err != nil {
		return err
	}
	content, err := collectorconfig.Render(params)
	if err != nil {
		return err
	}
	collector, err := newCollector(content)
	if err != nil {
		return err
	}
	log.Info("Agent 启动", "version", buildinfo.Version(), "collector", libraryVersion(), "node", params.NodeName)
	return collector.Run(ctx)
}

// newCollector 按生成好的配置建采集器
func newCollector(content []byte) (*otelcol.Collector, error) {
	collector, err := otelcol.NewCollector(otelcol.CollectorSettings{
		Factories: components,
		// 版本写采集器的库的：它会写进指标的来源（scope），与用官方程序时一样；我们自己的版本在启动那条日志里
		BuildInfo:              component.BuildInfo{Command: "atlhyper-agent", Description: "AtlHyper Agent", Version: libraryVersion()},
		ConfigProviderSettings: configFrom(content),
	})
	if err != nil {
		return nil, fmt.Errorf("建采集器：%w", err)
	}
	return collector, nil
}

func configFrom(content []byte) otelcol.ConfigProviderSettings {
	return otelcol.ConfigProviderSettings{ResolverSettings: confmap.ResolverSettings{
		URIs:              []string{inMemoryScheme + ":agent"},
		ProviderFactories: []confmap.ProviderFactory{confmap.NewProviderFactory(func(confmap.ProviderSettings) confmap.Provider { return inMemory{content} })},
	}}
}

const inMemoryScheme = "atlhyper"

// inMemory 采集器的配置直接从内存里给，不写成文件
type inMemory struct{ content []byte }

func (s inMemory) Retrieve(context.Context, string, confmap.WatcherFunc) (*confmap.Retrieved, error) {
	return confmap.NewRetrievedFromYAML(s.content)
}

func (inMemory) Scheme() string { return inMemoryScheme }

func (inMemory) Shutdown(context.Context) error { return nil }

// collectorModule 采集器的库里管起停的那一个；别的几个与它同一版
const collectorModule = "go.opentelemetry.io/collector/otelcol"

// libraryVersion 编进来的采集器的库是哪一版，不带 v
func libraryVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, module := range info.Deps {
			if module.Path == collectorModule && len(module.Version) > 1 {
				return module.Version[1:]
			}
		}
	}
	return buildinfo.Unknown
}
