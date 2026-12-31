package nodemetrics

import (
	"context"
	"errors"
	"log/slog"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/pdata/pmetric"

	"AtlHyper/atlhyper_agent/nodemetrics/programs"
	"AtlHyper/atlhyper_agent/nodemetrics/readset"
	"AtlHyper/model_v3/metrics"
)

const programScope = "AtlHyper/atlhyper_agent/nodemetrics/programs"

// programUsage 每个程序用了多少：与这台机器的指标同一拍读、同一批送，不多一次请求
type programUsage struct {
	config *Config
	writer writer
	log    *slog.Logger
	reader interface { // 看不到 cgroup 的、关着的为 nil
		Read(at time.Time) ([]programs.Reading, error)
	}
	saidAt time.Time // 上一次说关着是什么时候
}

// readsPrograms 读脚本的那一份不重复读
func (c *Config) readsPrograms() bool { return c.Read != readset.Scripts }

func (p *programUsage) start(context.Context, component.Host) error {
	if p.config.SkipPrograms { // 一样都不读，只隔一会儿说一声
		return nil
	}
	if runtime.GOOS == onMac {
		p.reader = openMacPrograms()
		return nil
	}
	reader, err := programs.Open(p.config.Paths.Proc, p.config.Paths.Sys, timedServices)
	if err != nil { // 别的照样读
		p.log.Warn("这台机器说不出每个程序用了多少", "err", err)
		return nil
	}
	p.reader = reader
	return nil
}

func (p *programUsage) scrape(context.Context) (pmetric.Metrics, error) {
	at := time.Now()
	if p.config.SkipPrograms {
		return p.sayOff(at), nil
	}
	if p.reader == nil {
		return pmetric.NewMetrics(), nil
	}
	readings, err := p.reader.Read(at)
	if err != nil {
		return pmetric.NewMetrics(), errors.Join(errors.New("读每个程序的用量"), err)
	}
	return p.writer.writePrograms(readings, at), nil
}

// sayOff 说一声这台关着
func (p *programUsage) sayOff(at time.Time) pmetric.Metrics {
	if !p.saidAt.IsZero() && at.Sub(p.saidAt) <= metrics.ProgramRestEvery-metrics.ProgramCPUEvery/2 {
		return pmetric.NewMetrics()
	}
	p.saidAt = at
	out, group := p.writer.programsOut()
	metric := group.Metrics().AppendEmpty()
	metric.SetName(metrics.MetricProgramsOff)
	metric.SetUnit("1")
	point := metric.SetEmptyGauge().DataPoints().AppendEmpty()
	point.SetTimestamp(stampOf(at))
	point.SetDoubleValue(1)
	return out
}

func (w writer) programsOut() (pmetric.Metrics, pmetric.ScopeMetrics) {
	out := pmetric.NewMetrics()
	resource := out.ResourceMetrics().AppendEmpty()
	w.resource(resource.Resource().Attributes())
	group := resource.ScopeMetrics().AppendEmpty()
	group.Scope().SetName(programScope)
	group.Scope().SetVersion(w.version)
	return out, group
}

// writePrograms 类型照 OpenTelemetry 的约定：占用率是当前值，内存是可增可减的累计值，读写是这一段的增量
func (w writer) writePrograms(readings []programs.Reading, at time.Time) pmetric.Metrics {
	if len(readings) == 0 {
		return pmetric.NewMetrics()
	}
	out, group := w.programsOut()
	for _, reading := range readings {
		metric := group.Metrics().AppendEmpty()
		metric.SetName(reading.Metric)
		var points pmetric.NumberDataPointSlice
		switch reading.Metric {
		case metrics.MetricProgramCPU:
			metric.SetUnit("1")
			points = metric.SetEmptyGauge().DataPoints()
		default:
			metric.SetUnit("By")
			sum := metric.SetEmptySum()
			sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
			if reading.Metric == metrics.MetricProgramDiskIO {
				sum.SetAggregationTemporality(pmetric.AggregationTemporalityDelta)
				sum.SetIsMonotonic(true)
			}
			points = sum.DataPoints()
		}
		add := func(kind metrics.ProgramKind, key metrics.ProgramKey, value float64) {
			point := points.AppendEmpty()
			if !reading.Since.IsZero() {
				point.SetStartTimestamp(stampOf(reading.Since))
			}
			point.SetTimestamp(stampOf(at))
			point.SetDoubleValue(value)
			attrs := point.Attributes()
			attrs.PutStr(metrics.AttrProgramKind, string(kind)) // 按名字排好先后，空的不写：同 labels
			for _, one := range [][2]string{{metrics.AttrContainerID, key.Container}, {metrics.AttrDiskDirection, reading.Direction},
				{metrics.AttrProgramName, key.Program}, {metrics.AttrProgramUnit, key.Unit}} {
				if one[1] != "" {
					attrs.PutStr(one[0], one[1])
				}
			}
		}
		add(metrics.ProgramTotal, metrics.ProgramKey{}, reading.Total)
		for _, row := range reading.Rows {
			add(row.Kind, row.Key, row.Value)
		}
	}
	return out
}

// timed 上一次读脚本时看到的定时器起的是哪几个服务。只有外面的机器读脚本
var timed atomic.Pointer[map[string]bool]

func timedServices() map[string]bool {
	if known := timed.Load(); known != nil {
		return *known
	}
	return nil
}

// noteTimed 定时器起的是与它同名的服务
func noteTimed(names []string) {
	set := map[string]bool{}
	for _, name := range names {
		set[strings.TrimSuffix(name, ".timer")+".service"] = true
	}
	timed.Store(&set)
}

func newProgramUsage(c *Config, w writer, log *slog.Logger) *programUsage {
	if !c.readsPrograms() {
		return nil
	}
	return &programUsage{config: c, writer: w, log: log}
}
