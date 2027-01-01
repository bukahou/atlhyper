package podintake

import (
	"context"
	"errors"
	"strings"
	"time"

	"go.opentelemetry.io/collector/consumer"
	"go.opentelemetry.io/collector/consumer/consumererror"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/ptrace"

	"AtlHyper/common/collectorconfig"
)

// errNoOrigin 不会发生：每条连接都经过 gate。真有的话不收，不当成机器自己的
var errNoOrigin = consumererror.NewPermanent(errors.New("说不出这一批是从哪条连接来的"))

// stamp 每份资源写上是谁送来的
func stamp(ctx context.Context, resources func(func(pcommon.Resource))) error {
	from, ok := originOf(ctx)
	if !ok {
		return errNoOrigin
	}
	createdBefore := time.Now().Add(collectorconfig.SenderClockSlack).UTC().Format(collectorconfig.SenderTimeLayout)
	resources(func(r pcommon.Resource) {
		attributes := r.Attributes()
		attributes.RemoveIf(func(key string, _ pcommon.Value) bool { return strings.HasPrefix(key, collectorconfig.SenderPrefix) })
		if from.isPod {
			attributes.PutStr(collectorconfig.SenderPodIP, from.address.String())
			attributes.PutStr(collectorconfig.SenderCreatedBefore, createdBefore)
		}
	})
	return nil
}

// 官方的接收器解开的就是这一份，没有别人在用，可以直接改
var changesData = consumer.WithCapabilities(consumer.Capabilities{MutatesData: true})

func stampTraces(next consumer.Traces) (consumer.Traces, error) {
	return consumer.NewTraces(func(ctx context.Context, td ptrace.Traces) error {
		if err := stamp(ctx, func(each func(pcommon.Resource)) {
			for _, r := range td.ResourceSpans().All() {
				each(r.Resource())
			}
		}); err != nil {
			return err
		}
		return next.ConsumeTraces(ctx, td)
	}, changesData)
}

func stampMetrics(next consumer.Metrics) (consumer.Metrics, error) {
	return consumer.NewMetrics(func(ctx context.Context, md pmetric.Metrics) error {
		if err := stamp(ctx, func(each func(pcommon.Resource)) {
			for _, r := range md.ResourceMetrics().All() {
				each(r.Resource())
			}
		}); err != nil {
			return err
		}
		return next.ConsumeMetrics(ctx, md)
	}, changesData)
}

func stampLogs(next consumer.Logs) (consumer.Logs, error) {
	return consumer.NewLogs(func(ctx context.Context, ld plog.Logs) error {
		if err := stamp(ctx, func(each func(pcommon.Resource)) {
			for _, r := range ld.ResourceLogs().All() {
				each(r.Resource())
			}
		}); err != nil {
			return err
		}
		return next.ConsumeLogs(ctx, ld)
	}, changesData)
}
