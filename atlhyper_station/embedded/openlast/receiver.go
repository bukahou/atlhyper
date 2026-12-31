// Package openlast 接应用数据的端口最后才开：官方的 otlp 接收器，只改什么时候开始听。
//
// 链路、指标、日志共用一个接收器，官方的写法是哪一路的下游先准备好就开口。别的两路这时还没有准备好（k8sattributes 要先读完集群里的 Pod），
// 而发送方攒着的正等着这一刻：先涌进来的那一批标不上是哪个 Pod。这里等每一路的下游都好了才开。
package openlast

import (
	"context"
	"sync"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/receiver"
	"go.opentelemetry.io/collector/receiver/otlpreceiver"
)

// NewFactory 类型与每一项设置都是官方的，配置不用改
func NewFactory() receiver.Factory {
	official, ports := otlpreceiver.NewFactory(), &openings{byConfig: map[component.Config]*opening{}}
	return receiver.NewFactory(official.Type(), official.CreateDefaultConfig,
		receiver.WithTraces(func(ctx context.Context, set receiver.Settings, cfg component.Config, next consumer.Traces) (receiver.Traces, error) {
			return ports.add(cfg)(official.CreateTraces(ctx, set, cfg, next))
		}, official.TracesStability()),
		receiver.WithMetrics(func(ctx context.Context, set receiver.Settings, cfg component.Config, next consumer.Metrics) (receiver.Metrics, error) {
			return ports.add(cfg)(official.CreateMetrics(ctx, set, cfg, next))
		}, official.MetricsStability()),
		receiver.WithLogs(func(ctx context.Context, set receiver.Settings, cfg component.Config, next consumer.Logs) (receiver.Logs, error) {
			return ports.add(cfg)(official.CreateLogs(ctx, set, cfg, next))
		}, official.LogsStability()),
	)
}

// openings 一份设置是一个接收器，几路共用；与官方的一样按设置认
type openings struct {
	mu       sync.Mutex
	byConfig map[component.Config]*opening
}

func (o *openings) add(cfg component.Config) func(component.Component, error) (*signal, error) {
	return func(inner component.Component, err error) (*signal, error) {
		if err != nil {
			return nil, err
		}
		o.mu.Lock()
		defer o.mu.Unlock()
		shared := o.byConfig[cfg]
		if shared == nil {
			shared = &opening{forget: func() {
				o.mu.Lock()
				defer o.mu.Unlock()
				delete(o.byConfig, cfg)
			}}
			o.byConfig[cfg] = shared
		}
		s := &signal{Component: inner, shared: shared}
		shared.mu.Lock()
		defer shared.mu.Unlock()
		shared.waiting = append(shared.waiting, s)
		return s, nil
	}
}

// opening 一个接收器的几路里还有哪几路没有准备好
type opening struct {
	mu      sync.Mutex
	waiting []*signal
	ready   []*signal
	forget  func()
}

// signal 链路、指标、日志里的一路
type signal struct {
	component.Component
	shared *opening
	host   component.Host
}

// Start 采集器起这一路的时候，它的下游已经都起来了。最后一路起的时候才真的开口
func (s *signal) Start(ctx context.Context, host component.Host) error {
	o := s.shared
	o.mu.Lock()
	defer o.mu.Unlock()
	s.host = host
	for i, waiting := range o.waiting {
		if waiting == s {
			o.waiting = append(o.waiting[:i:i], o.waiting[i+1:]...)
			o.ready = append(o.ready, s)
			break
		}
	}
	if len(o.waiting) > 0 {
		return nil
	}
	for _, ready := range o.ready { // 官方的只在头一次真的开口，后面几次是让它往各路都报状态
		if err := ready.Component.Start(ctx, ready.host); err != nil {
			return err
		}
	}
	return nil
}

func (s *signal) Shutdown(ctx context.Context) error {
	s.shared.forget()
	return s.Component.Shutdown(ctx)
}
