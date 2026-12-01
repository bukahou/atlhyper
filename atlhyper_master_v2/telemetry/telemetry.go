// Package telemetry AtlHyper 自己的 OpenTelemetry：链路（调大模型的每一段）与 Go 运行时指标经 OTLP 发给采集器，
// 与集群里别的服务走同一条路进 ClickHouse，「AI 应用」、服务详情的「运行时」就能像看别的服务一样看 AtlHyper 自己。
//
// 没配导出地址时什么都不装：全局保持 OpenTelemetry 的空实现，埋点处照常调用、不产生任何数据。
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"time"

	runtimemetrics "go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"

	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/common/logger"
)

var log = logger.Module("Telemetry")

// metricInterval 指标多久发一次（与大多数应用的默认一致）
const metricInterval = 15 * time.Second

// Provider 装上的导出（随 Master 停止时关闭，关闭时把还没发出去的发完）
type Provider struct {
	shutdowns []func(context.Context) error
}

// Enabled 是否在导出
func (p *Provider) Enabled() bool { return len(p.shutdowns) > 0 }

// Shutdown 关闭导出；没装时为空操作
func (p *Provider) Shutdown(ctx context.Context) error {
	var errs []error
	for i := len(p.shutdowns) - 1; i >= 0; i-- {
		if err := p.shutdowns[i](ctx); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Setup 按配置装上导出并设为全局。导出地址为空时不导出（启动日志写明）
func Setup(ctx context.Context, cfg config.TelemetryConfig) (*Provider, error) {
	p := &Provider{}
	if cfg.OTLPEndpoint == "" {
		log.Info("没有配置 OTEL_EXPORTER_OTLP_ENDPOINT，AtlHyper 自己的链路与运行时指标不导出（「AI 应用」与服务的「运行时」里不会有 AtlHyper）")
		return p, nil
	}
	res, err := newResource(ctx, cfg)
	if err != nil {
		return nil, err
	}
	traceExp, err := otlptracegrpc.New(ctx, otlptracegrpc.WithEndpointURL(cfg.OTLPEndpoint))
	if err != nil {
		return nil, fmt.Errorf("链路导出: %w", err)
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(traceExp), sdktrace.WithResource(res))
	otel.SetTracerProvider(tp)
	p.shutdowns = append(p.shutdowns, tp.Shutdown)

	// 运行时指标：协程、内存等（contrib/instrumentation/runtime），调度等待的直方图经 Producer 一起发
	metricExp, err := otlpmetricgrpc.New(ctx, otlpmetricgrpc.WithEndpointURL(cfg.OTLPEndpoint))
	if err != nil {
		_ = p.Shutdown(ctx)
		return nil, fmt.Errorf("指标导出: %w", err)
	}
	reader := sdkmetric.NewPeriodicReader(metricExp, sdkmetric.WithInterval(metricInterval), sdkmetric.WithProducer(runtimemetrics.NewProducer()))
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader), sdkmetric.WithResource(res))
	otel.SetMeterProvider(mp)
	p.shutdowns = append(p.shutdowns, mp.Shutdown)
	if err := runtimemetrics.Start(runtimemetrics.WithMeterProvider(mp)); err != nil {
		_ = p.Shutdown(ctx)
		return nil, fmt.Errorf("运行时指标: %w", err)
	}

	// 导出失败（采集器暂时连不上）只记日志，不影响业务
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		log.Warn("OpenTelemetry 导出出错", "err", err)
	}))
	log.Info("AtlHyper 自己的链路与运行时指标开始导出", "service", cfg.ServiceName, "namespace", cfg.PodNamespace, "metricInterval", metricInterval.String())
	return p, nil
}

// newResource service.name 与集群里 Master 的 K8s Service 同名（服务页按名字对上）；
// 命名空间与 Pod 来自 Downward API，没有时不写
func newResource(ctx context.Context, cfg config.TelemetryConfig) (*resource.Resource, error) {
	attrs := []attribute.KeyValue{semconv.ServiceName(cfg.ServiceName)}
	if cfg.PodNamespace != "" {
		attrs = append(attrs, semconv.ServiceNamespace(cfg.PodNamespace), semconv.K8SNamespaceName(cfg.PodNamespace))
	}
	if cfg.PodName != "" {
		attrs = append(attrs, semconv.K8SPodName(cfg.PodName))
	}
	res, err := resource.New(ctx, resource.WithTelemetrySDK(), resource.WithAttributes(attrs...))
	if err != nil {
		return nil, fmt.Errorf("OpenTelemetry 资源属性: %w", err)
	}
	return res, nil
}
