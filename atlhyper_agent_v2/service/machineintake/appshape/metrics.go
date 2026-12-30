package appshape

import (
	"time"

	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	common "go.opentelemetry.io/proto/otlp/common/v1"
	metrics "go.opentelemetry.io/proto/otlp/metrics/v1"
	"google.golang.org/protobuf/proto"

	"AtlHyper/atlhyper_agent_v2/service/machineintake/otlpbody"
	"AtlHyper/atlhyper_agent_v2/service/machineintake/quota"
	"AtlHyper/model_v3/apm"
)

// maxBuckets 一个直方图最多几个桶
const maxBuckets = 256

// Metrics 整理一批指标；一个指标是一份
func Metrics(body []byte, encoding string, from Sender, now time.Time) (Batch, error) {
	var req colmetrics.ExportMetricsServiceRequest
	if err := otlpbody.Decode(body, encoding, &req); err != nil {
		return Batch{}, err
	}
	type group struct {
		rest  *metrics.ResourceMetrics
		list  []*metrics.Metric
		first int // 第一个是第几份
	}
	var groups []group
	var items []quota.Item
	for _, rm := range req.ResourceMetrics {
		who := identify(rm.Resource, from)
		for _, sm := range rm.ScopeMetrics {
			g := group{first: len(items), rest: &metrics.ResourceMetrics{Resource: who.resource, ScopeMetrics: []*metrics.ScopeMetrics{{Scope: tidyScope(sm.Scope)}}}}
			for _, m := range sm.Metrics {
				if !apm.IsAppMetric(m.GetName()) || len(m.Name) > maxWord {
					continue
				}
				if at, ok := tidyMetric(m, now); ok {
					g.list = append(g.list, m)
					items = append(items, quota.Item{At: at, Size: int64(proto.Size(m)), Count: 1, Refused: who.refused})
				}
			}
			groups = append(groups, g)
		}
	}
	return Batch{items: items, encode: func(keep []bool) proto.Message {
		out := &colmetrics.ExportMetricsServiceRequest{}
		for _, g := range groups {
			var list []*metrics.Metric
			for i, m := range g.list {
				if keep[g.first+i] {
					list = append(list, m)
				}
			}
			if len(list) > 0 {
				g.rest.ScopeMetrics[0].Metrics = list
				out.ResourceMetrics = append(out.ResourceMetrics, g.rest)
			}
		}
		return out
	}}, nil
}

// tidyMetric 就地收拾一个指标，at 是它第一个数据点的时刻；一个数据点都不剩时 ok 为假
func tidyMetric(m *metrics.Metric, now time.Time) (at time.Time, ok bool) {
	m.Name, m.Description, m.Unit, m.Metadata = otlpbody.Tidy(m.Name, maxWord), "", otlpbody.Tidy(m.Unit, maxWord), nil
	switch data := m.Data.(type) {
	case *metrics.Metric_Gauge:
		return tidyPoints(&data.Gauge.DataPoints, now, func(p *metrics.NumberDataPoint) bool { p.Exemplars = nil; return true })
	case *metrics.Metric_Sum:
		return tidyPoints(&data.Sum.DataPoints, now, func(p *metrics.NumberDataPoint) bool { p.Exemplars = nil; return true })
	case *metrics.Metric_Histogram:
		return tidyPoints(&data.Histogram.DataPoints, now, func(p *metrics.HistogramDataPoint) bool {
			p.Exemplars = nil
			return len(p.BucketCounts) <= maxBuckets && len(p.ExplicitBounds) <= maxBuckets
		})
	case *metrics.Metric_ExponentialHistogram:
		return tidyPoints(&data.ExponentialHistogram.DataPoints, now, func(p *metrics.ExponentialHistogramDataPoint) bool {
			p.Exemplars = nil
			return len(p.GetPositive().GetBucketCounts()) <= maxBuckets && len(p.GetNegative().GetBucketCounts()) <= maxBuckets
		})
	}
	return at, false // 摘要（summary）没有 SDK 会送
}

type dataPoint interface {
	*metrics.NumberDataPoint | *metrics.HistogramDataPoint | *metrics.ExponentialHistogramDataPoint
	GetTimeUnixNano() uint64
	GetAttributes() []*common.KeyValue
}

func tidyPoints[P dataPoint](points *[]P, now time.Time, tidy func(P) bool) (first time.Time, ok bool) {
	kept := make([]P, 0, len(*points))
	for _, p := range *points {
		at, inTime := moment(p.GetTimeUnixNano(), now)
		if !inTime || p.GetTimeUnixNano() == 0 || !tidy(p) {
			continue
		}
		setLabels(p, tidyAttributes(p.GetAttributes(), maxLabels, maxWord))
		if len(kept) == 0 {
			first = at
		}
		kept = append(kept, p)
	}
	*points = kept
	return first, len(kept) > 0
}

func setLabels(p any, labels []*common.KeyValue) {
	switch p := p.(type) {
	case *metrics.NumberDataPoint:
		p.Attributes = labels
	case *metrics.HistogramDataPoint:
		p.Attributes = labels
	case *metrics.ExponentialHistogramDataPoint:
		p.Attributes = labels
	}
}
