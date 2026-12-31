package nodemetrics

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/collector/pdata/pmetric"

	"AtlHyper/atlhyper_agent/diskhealth"
	"AtlHyper/atlhyper_agent/nodemetrics/readset"
	"AtlHyper/model_v3/metrics"
)

const diskScope = "AtlHyper/atlhyper_agent/diskhealth"

// diskHealth 把小程序写下的那个文件送出去。它自己打不开任何一块盘
type diskHealth struct {
	file   string
	writer writer
	log    *slog.Logger

	sentAt time.Time // 上一次什么时候送的
	sent   time.Time // 送的是哪一刻读的那一份
}

func newDiskHealth(c *Config, w writer, log *slog.Logger) *diskHealth {
	if c.Disks == "" || c.Read == readset.Scripts {
		return nil
	}
	return &diskHealth{file: c.Disks, writer: w, log: log}
}

func (h *diskHealth) scrape(context.Context) (pmetric.Metrics, error) { return h.at(time.Now()) }

func (h *diskHealth) at(now time.Time) (pmetric.Metrics, error) {
	report, err := diskhealth.ReadReport(h.file)
	missing := ""
	switch {
	case errors.Is(err, os.ErrNotExist):
		missing = metrics.DiskReaderNotInstalled
	case err != nil:
		return pmetric.NewMetrics(), errors.Join(errors.New("读盘的健康"), err)
	case now.Sub(report.At) > metrics.DiskReaderSilentFor:
		missing = metrics.DiskReaderStopped
	}
	if report.At.Equal(h.sent) && !h.sentAt.IsZero() && now.Sub(h.sentAt) < metrics.DiskHealthEvery {
		return pmetric.NewMetrics(), nil
	}
	h.sent, h.sentAt = report.At, now
	return h.writer.writeDisks(report, missing, now), nil
}

type label [2]string

// writeDisks 不知道的不写，⛔ 不写成 0。停了的照样送上一次读到的，连同是哪一刻的
func (w writer) writeDisks(report diskhealth.Report, missing string, now time.Time) pmetric.Metrics {
	out := pmetric.NewMetrics()
	resource := out.ResourceMetrics().AppendEmpty()
	w.resource(resource.Resource().Attributes())
	group := resource.ScopeMetrics().AppendEmpty()
	group.Scope().SetName(diskScope)
	group.Scope().SetVersion(w.version)
	gauge := func(name, unit string, value float64, labels ...label) {
		metric := group.Metrics().AppendEmpty()
		metric.SetName(name)
		metric.SetUnit(unit)
		point := metric.SetEmptyGauge().DataPoints().AppendEmpty()
		point.SetTimestamp(stampOf(now))
		point.SetDoubleValue(value)
		for _, one := range labels {
			if one[1] != "" {
				point.Attributes().PutStr(one[0], one[1])
			}
		}
	}
	if missing != "" {
		gauge(metrics.MetricDiskReaderMissing, "1", 1, label{metrics.AttrReaderMissing, missing})
	}
	for _, disk := range report.Disks {
		common := []label{{metrics.AttrHardwareID, disk.Device}, {metrics.AttrHardwareModel, disk.Model}, {metrics.AttrDiskType, string(disk.Kind)}}
		put := func(name, unit string, value float64, more ...label) {
			gauge(name, unit, value, append(common[:len(common):len(common)], more...)...)
		}
		put(metrics.MetricDiskSize, "By", float64(disk.Bytes))
		if disk.Unread != "" {
			put(metrics.MetricDiskHealthNone, "1", 1, label{metrics.AttrDiskUnread, string(disk.Unread)})
		}
		h := disk.Health
		if h == nil {
			continue
		}
		put(metrics.MetricDiskHealthAt, "s", float64(disk.ReadAt.Unix()))
		put(metrics.MetricHardwareStatus, "1", 1, label{metrics.AttrHardwareType, metrics.HardwarePhysicalDisk}, label{metrics.AttrHardwareState, stateOf(h.Failing)})
		if h.EnduranceUsed != nil {
			put(metrics.MetricDiskEndurance, "1", 1-*h.EnduranceUsed, label{metrics.AttrDiskState, metrics.DiskRemaining})
		}
		if h.Celsius != nil {
			put(metrics.MetricDiskTemperature, "Cel", *h.Celsius)
		}
		uncorrectable := metrics.SMARTUncorrectable
		if disk.Kind == diskhealth.NVMe {
			uncorrectable = metrics.SMARTMediaErrors
		}
		for _, one := range []struct {
			value     *uint64
			name      string
			unit      string
			attribute string
		}{
			{h.BytesWritten, metrics.MetricDiskWritten, "By", ""}, {h.BytesRead, metrics.MetricDiskRead, "By", ""},
			{h.Reallocated, metrics.MetricDiskSMART, "1", metrics.SMARTReallocated}, {h.Pending, metrics.MetricDiskSMART, "1", metrics.SMARTPending},
			{h.Uncorrectable, metrics.MetricDiskSMART, "1", uncorrectable}, {h.PowerOnHours, metrics.MetricDiskSMART, "1", metrics.SMARTPowerOnHours},
		} {
			if one.value != nil {
				put(one.name, one.unit, float64(*one.value), label{metrics.AttrSMARTAttribute, one.attribute})
			}
		}
		if h.SpareLeft != nil && h.SpareLimit != nil {
			put(metrics.MetricDiskSMART, "1", *h.SpareLeft, label{metrics.AttrSMARTAttribute, metrics.SMARTSpare})
			put(metrics.MetricDiskSMART, "1", *h.SpareLimit, label{metrics.AttrSMARTAttribute, metrics.SMARTSpareThreshold})
		}
	}
	return out
}

// stateOf 已经只读的是坏了，别的是盘自己说快坏了
func stateOf(failing []diskhealth.Failure) string {
	state := metrics.HardwareOK
	for _, one := range failing {
		if one == diskhealth.ReadOnly {
			return metrics.HardwareFailed
		}
		state = metrics.HardwarePredictedToFail
	}
	return state
}
