package history

import (
	"context"
	"fmt"
	"slices"
	"time"

	ingressquery "AtlHyper/atlhyper_station/repository/ch/query/ingress"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/command"
	"AtlHyper/model/history"
	"AtlHyper/model/slo"
)

// siteHourLead 往前多看多久：计数器的增量要有前一份才算得出，每小时的头一份的增量记在这一小时；
// 刚起来的入口也靠它认出「从零数起」的那几条（见 bornLater）
const siteHourLead = 10 * time.Minute

// SiteHours 见 repository.HistoryHoursRepository。耗时分布没查到时整个算失败：存下来就改不了了，不存半份
func (r *historyHoursRepository) SiteHours(ctx context.Context, rng command.HourRange) ([]slo.SLOHistoryPoint, error) {
	from := rng.From.UTC()
	points, latencyErr, err := r.slo(ctx, ingressquery.IngressSeriesTimeFilter, []any{from.Add(-siteHourLead), rng.To.UTC()}, 3600)
	if err == nil {
		err = latencyErr
	}
	if err != nil {
		return nil, fmt.Errorf("按小时统计入口: %w", err)
	}
	return slices.DeleteFunc(points, func(p slo.SLOHistoryPoint) bool { return p.Timestamp.Before(from) }), nil
}

// SiteCounts 见 repository.HistoryHoursRepository
func (r *historyHoursRepository) SiteCounts(ctx context.Context, rng command.HourRange) ([]history.HourCount, error) {
	return r.countSamples(ctx, "otel_metrics_sum", metricnames.MetricIngressRequests, rng)
}
