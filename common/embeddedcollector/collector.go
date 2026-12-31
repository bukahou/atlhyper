// Package embeddedcollector 把官方采集器的库当成程序的一部分跑：配置从内存里给，不写成文件。编进哪些部件由用它的程序自己说。
package embeddedcollector

import (
	"context"
	"fmt"
	"runtime/debug"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/confmap/xconfmap"
	"go.opentelemetry.io/collector/otelcol"

	"AtlHyper/common/buildinfo"
)

// StopWhen 采集器什么时候停
type StopWhen int

const (
	StopOnSignals StopWhen = iota // 自己接停止信号（SIGTERM、SIGINT）：一个进程里只有它一个
	StopByCaller                  // 只在 Run 的 ctx 取消时停：一个进程里有几个，由外面统一管
)

// Program 编了采集器的那个程序
type Program struct {
	Command     string
	Description string
	Components  func() (otelcol.Factories, error) // 编进了哪些部件：生成的配置用到哪些就是哪些，别的不编
}

// NewCollector 按生成好的配置建采集器
func (p Program) NewCollector(content []byte, stop StopWhen) (*otelcol.Collector, error) {
	collector, err := otelcol.NewCollector(otelcol.CollectorSettings{
		Factories:               p.Components,
		DisableGracefulShutdown: stop == StopByCaller,
		// 版本写采集器的库的：它会写进指标的来源（scope），与用官方程序时一样；我们自己的版本在启动那条日志里
		BuildInfo:              component.BuildInfo{Command: p.Command, Description: p.Description, Version: LibraryVersion()},
		ConfigProviderSettings: configFrom(content),
		// gRPC 的日志设置整个程序只有一份，又不许在用着 gRPC 时改：外面的机器上几块采集器各自起停，后起的那块会在前一块收着数据时去改它。
		// 不改的话 gRPC 自己把错误写到标准错误，那里就是我们的日志
		SkipSettingGRPCLogger: true,
	})
	if err != nil {
		return nil, fmt.Errorf("建采集器：%w", err)
	}
	return collector, nil
}

// Check 按各部件自己的规矩核对配置：有没有编进来、每一项设置认不认得。不真的建
func (p Program) Check(ctx context.Context, content []byte) error {
	factories, err := p.Components()
	if err != nil {
		return err
	}
	provider, err := otelcol.NewConfigProvider(configFrom(content))
	if err != nil {
		return err
	}
	cfg, err := provider.Get(ctx, factories)
	if err != nil {
		return err
	}
	return xconfmap.Validate(cfg)
}

func configFrom(content []byte) otelcol.ConfigProviderSettings {
	return otelcol.ConfigProviderSettings{ResolverSettings: confmap.ResolverSettings{
		URIs:              []string{inMemoryScheme + ":config"},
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

// LibraryVersion 编进来的采集器的库是哪一版，不带 v
func LibraryVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, module := range info.Deps {
			if module.Path == collectorModule && len(module.Version) > 1 {
				return module.Version[1:]
			}
		}
	}
	return buildinfo.Unknown
}
