// Package telemetry AtlHyper 自己的 OpenTelemetry：链路（收请求、调大模型的每一段）、Go 运行时指标与日志经 OTLP 发给采集器，
// 与集群里别的服务走同一条路进 ClickHouse，「AI 应用」、服务详情的「运行时」、日志页就能像看别的服务一样看 AtlHyper 自己。
// 日志在 stdout 之外多一个出口，stdout 照旧。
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
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"

	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/common/buildinfo"
	"AtlHyper/common/logger"
	"AtlHyper/common/selfresource"
)

var log = logger.Module("Telemetry")

// buildVersion 构建时写进二进制的版本（测试换掉）
var buildVersion = buildinfo.Version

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
		log.Info("没有配置 OTEL_EXPORTER_OTLP_ENDPOINT，AtlHyper 自己的链路、运行时指标与日志不导出（日志只写 stdout；「AI 应用」、服务的「运行时」与日志页里不会有 AtlHyper）")
		return p, nil
	}
	res, err := newResource(ctx, cfg)
	if err != nil {
		return nil, err
	}
	logIdentity(res)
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

	// 日志：stdout 之外经 OTLP 发出（批量、异步：采集器不在时不挡写日志的一方，队列满了丢弃）
	logExp, err := otlploggrpc.New(ctx, otlploggrpc.WithEndpointURL(cfg.OTLPEndpoint))
	if err != nil {
		_ = p.Shutdown(ctx)
		return nil, fmt.Errorf("日志导出: %w", err)
	}
	installLogs(p, sdklog.NewBatchProcessor(logExp), res)

	// 导出失败（采集器暂时连不上）只留痕、不影响业务；隔一段时间记一条，不刷屏
	otel.SetErrorHandler(newExportErrorReporter(time.Now, log.Warn))
	log.Info("AtlHyper 自己的链路、运行时指标与日志开始导出", "service", cfg.ServiceName, "namespace", cfg.PodNamespace,
		"metricInterval", metricInterval.String(), "logs", "INFO 及以上，stdout 照旧")
	return p, nil
}

// newResource 资源属性：service.name 与集群里 Master 的 K8s Service 同名（服务页按名字对上）；服务的命名空间、环境、版本、
// 实例、K8s 落点从现有配置推出（selfresource）；标准变量 OTEL_RESOURCE_ATTRIBUTES / OTEL_SERVICE_NAME 给了的以它为准
func newResource(ctx context.Context, cfg config.TelemetryConfig) (*resource.Resource, error) {
	id := selfresource.Resolve(selfresource.Inputs{K8sNamespace: cfg.PodNamespace, PodName: cfg.PodName, Version: buildVersion()})
	attrs := append([]attribute.KeyValue{semconv.ServiceName(cfg.ServiceName)}, id.Attributes()...)
	// 后面的盖过前面的：推出来的在前，标准变量在后
	res, err := resource.New(ctx, resource.WithTelemetrySDK(), resource.WithAttributes(attrs...), resource.WithFromEnv())
	if err != nil {
		return nil, fmt.Errorf("OpenTelemetry 资源属性（检查 OTEL_RESOURCE_ATTRIBUTES 的格式）: %w", err)
	}
	return res, nil
}

// SelfIdentity AtlHyper 自己在链路里报的服务身份（服务名、服务的命名空间、环境），与 newResource 报出去的同一份；
// 「AI 应用」页据此认出哪几行是自己的。资源属性的格式不对时只有配置里的服务名
func SelfIdentity(ctx context.Context, cfg config.TelemetryConfig) (service, namespace, environment string) {
	res, err := newResource(ctx, cfg)
	if err != nil {
		return cfg.ServiceName, "", ""
	}
	get := func(k attribute.Key) string {
		v, _ := res.Set().Value(k)
		return v.AsString()
	}
	return get(semconv.ServiceNameKey), get(semconv.ServiceNamespaceKey), get(semconv.DeploymentEnvironmentNameKey)
}

// logIdentity 启动日志：报的身份，与还缺的标准项怎么补
func logIdentity(res *resource.Resource) {
	get := func(k attribute.Key) string {
		v, _ := res.Set().Value(k)
		return v.Emit()
	}
	log.Info("AtlHyper 自己的资源属性", "service", get(semconv.ServiceNameKey), "serviceNamespace", get(semconv.ServiceNamespaceKey),
		"environment", get(semconv.DeploymentEnvironmentNameKey), "version", get(semconv.ServiceVersionKey), "instance", get(semconv.ServiceInstanceIDKey))
	if missing := selfresource.Missing(res.Attributes()); len(missing) > 0 {
		log.Warn("资源属性里缺这几项标准项：没在 OTEL_RESOURCE_ATTRIBUTES 里给，也推不出（环境按命名空间「atlhyper-<环境>」推）", "missing", missing)
	}
}
