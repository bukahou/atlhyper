package probe

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
)

// Emitter 把一轮探测的结果发出去
type Emitter interface {
	Emit(ctx context.Context, results []Result) error
	Shutdown(ctx context.Context) error
}

// nopEmitter 没配 OTLP 出口：探测照跑（日志里能看到结果），结果不发
type nopEmitter struct{}

// NewNopEmitter 不发的发出端
func NewNopEmitter() Emitter { return nopEmitter{} }

func (nopEmitter) Emit(context.Context, []Result) error { return nil }
func (nopEmitter) Shutdown(context.Context) error       { return nil }

// otlpEmitter 每轮探测之后手动收集一次并导出：
//   - 同一轮的数据点时间相同，查询按时刻把各段耗时与结果对上
//   - 增量时间性：只导出这一轮记下的点，不会把已经不探测的域名的旧值一直重发
type otlpEmitter struct {
	mu       sync.Mutex
	provider *sdkmetric.MeterProvider
	reader   *sdkmetric.ManualReader
	exporter sdkmetric.Exporter
	duration metric.Float64Gauge
	status   metric.Int64Gauge
	errors   metric.Int64Counter
	certLeft metric.Float64Gauge
}

// allDelta 全部仪表都用增量：SDK 自带的 DeltaTemporalitySelector 对 Gauge 仍是累积，会把旧的点一直重发
func allDelta(sdkmetric.InstrumentKind) metricdata.Temporality { return metricdata.DeltaTemporality }

// NewOTLPEmitter endpoint 是标准的 OTEL_EXPORTER_OTLP_ENDPOINT（如 http://collector:4317，http 表示不加密）
func NewOTLPEmitter(ctx context.Context, endpoint, clusterID string) (Emitter, error) {
	exporter, err := otlpmetricgrpc.New(ctx,
		otlpmetricgrpc.WithEndpointURL(endpoint),
		otlpmetricgrpc.WithTemporalitySelector(allDelta),
	)
	if err != nil {
		return nil, fmt.Errorf("创建 OTLP 指标导出: %w", err)
	}
	return newOTLPEmitter(exporter, clusterID)
}

func newOTLPEmitter(exporter sdkmetric.Exporter, clusterID string) (*otlpEmitter, error) {
	reader := sdkmetric.NewManualReader(sdkmetric.WithTemporalitySelector(allDelta))
	res := resource.NewSchemaless(
		attribute.String("service.name", query.ProbeServiceName),
		attribute.String(query.ProbeResourceCluster, clusterID),
	)
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader), sdkmetric.WithResource(res))
	meter := provider.Meter("atlhyper/probe")
	e := &otlpEmitter{provider: provider, reader: reader, exporter: exporter}
	var err error
	if e.duration, err = meter.Float64Gauge(query.ProbeMetricDuration, metric.WithUnit("ms")); err != nil {
		return nil, err
	}
	if e.status, err = meter.Int64Gauge(query.ProbeMetricStatus, metric.WithUnit("1")); err != nil {
		return nil, err
	}
	if e.errors, err = meter.Int64Counter(query.ProbeMetricError, metric.WithUnit("{error}")); err != nil {
		return nil, err
	}
	if e.certLeft, err = meter.Float64Gauge(query.ProbeMetricCertLeft, metric.WithUnit("s")); err != nil {
		return nil, err
	}
	return e, nil
}

// Emit 记下这一轮的结果，收集并导出
func (e *otlpEmitter) Emit(ctx context.Context, results []Result) error {
	if len(results) == 0 {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, r := range results {
		record(ctx, e, r)
	}
	var rm metricdata.ResourceMetrics
	if err := e.reader.Collect(ctx, &rm); err != nil {
		return fmt.Errorf("收集探测指标: %w", err)
	}
	if err := e.exporter.Export(ctx, &rm); err != nil {
		return fmt.Errorf("导出探测指标: %w", err)
	}
	return nil
}

func record(ctx context.Context, e *otlpEmitter, r Result) {
	host := attribute.String(query.ProbeAttrHost, r.Host)
	path := attribute.String(query.ProbeAttrPath, r.Path)
	for _, ph := range []struct {
		name string
		v    float64
	}{
		{query.ProbePhaseDNS, r.Phases.DNS}, {query.ProbePhaseConnect, r.Phases.Connect},
		{query.ProbePhaseTLS, r.Phases.TLS}, {query.ProbePhaseTTFB, r.Phases.TTFB},
	} {
		if ph.v > 0 { // 没走到的段不记 0：会把平均值拉低
			e.duration.Record(ctx, ph.v, metric.WithAttributes(host, path, attribute.String(query.ProbeAttrPhase, ph.name)))
		}
	}
	e.duration.Record(ctx, r.TotalMs, metric.WithAttributes(host, path, attribute.String(query.ProbeAttrPhase, query.ProbePhaseTotal)))

	code, class := "", ""
	if r.StatusCode > 0 {
		code, class = strconv.Itoa(r.StatusCode), statusClass(r.StatusCode)
	}
	e.status.Record(ctx, 1, metric.WithAttributes(host, path,
		attribute.String(query.ProbeAttrStatusCode, code),
		attribute.String(query.ProbeAttrStatusClass, class),
		attribute.String(query.ProbeAttrErrorType, r.ErrorType)))
	if r.ErrorType != "" {
		e.errors.Add(ctx, 1, metric.WithAttributes(host, attribute.String(query.ProbeAttrErrorType, r.ErrorType)))
	}
	if !r.CertNotAfter.IsZero() {
		e.certLeft.Record(ctx, r.CertNotAfter.Sub(r.At).Seconds(), metric.WithAttributes(attribute.String(query.ProbeAttrCertTarget, r.Host)))
	}
}

// statusClass 200 → "2xx"
func statusClass(code int) string {
	if code < 100 || code > 599 {
		return ""
	}
	return strconv.Itoa(code/100) + "xx"
}

// Shutdown 关掉导出连接（最多等 5 秒）
func (e *otlpEmitter) Shutdown(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := e.provider.Shutdown(ctx); err != nil {
		return err
	}
	return e.exporter.Shutdown(ctx)
}
