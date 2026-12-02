"use client";

/**
 * 选中那一项的预测图：每天的最大用量 + 照现在的涨法往后推（虚线）+ 可能的范围。数据（含往后推的每一天）由后端给。
 */
import type { CapacityForecast, CapacityForecastDetail } from "@/api/capacity";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { forecastLabel, forecastSub } from "@/ui/capacity/capacity-text";
import { ForecastChart } from "@/ui/charts/ForecastChart";
import { Skeleton } from "@/ui/primitives/basic";

/** loading：列表还没取到；pending：这一项的详情还在取；failed / detailFailed：列表 / 详情没取到 */
export function ForecastChartCard({
  item,
  detail,
  loading,
  pending,
  failed = false,
  detailFailed = false,
}: {
  item: CapacityForecast | undefined;
  detail: CapacityForecastDetail | undefined;
  loading: boolean;
  pending: boolean;
  failed?: boolean;
  detailFailed?: boolean;
}) {
  const { t } = useI18n();
  const s = t.ui.capacity;
  const c = s.chart;
  if (failed) {
    return (
      <section className="card cc c7">
        <div className="empty">{t.ui.states.loadFailed}</div>
      </section>
    );
  }
  if (loading) {
    return (
      <section className="card cc c7">
        <Skeleton width="60%" />
      </section>
    );
  }
  if (!item) {
    return (
      <section className="card cc c7">
        <div className="empty">{s.forecasts.empty}</div>
      </section>
    );
  }
  const name = forecastLabel(item, s);
  const md = (day: string) => day.slice(5);
  return (
    <section className="card cc c7">
      <div className="cc-hd">
        <div>
          <b>{name}</b>
          <span className="mono">{forecastSub(item, s)}</span>
        </div>
        <strong>
          {Math.round(item.nowPct)}
          <small>{c.used}</small>
        </strong>
      </div>
      {pending ? (
        <div className="chart" style={{ height: 230 }}>
          <Skeleton width="100%" />
        </div>
      ) : !detail ? (
        <div className="empty">{detailFailed ? t.ui.states.loadFailed : c.empty}</div>
      ) : (
        <ForecastChart
          history={detail.history}
          projection={detail.projection}
          alertLine={detail.alertLine}
          empty={c.empty}
          text={{
            full: c.full,
            alert: fill(c.alert, { pct: detail.alertLine }),
            today: c.today,
            actual: c.actual,
            projected: c.projected,
            range: (low, high) => fill(c.range, { low: Math.round(low), high: Math.round(high) }),
            filled: c.filled,
            fullAt: detail.fullAt ? fill(c.fullAt, { date: md(detail.fullAt) }) : null,
            label: fill(c.aria, { name }),
          }}
        />
      )}
      <div className="legend">
        <span>
          <i className="s1" />
          {c.legendActual}
        </span>
        <span>
          <i className="dash" />
          {c.legendProjected}
        </span>
        <span>
          <i className="s1" style={{ opacity: 0.25 }} />
          {c.legendRange}
        </span>
      </div>
      {detail && detail.projection.length === 0 && <p className="xs mut2">{c.noProjection}</p>}
    </section>
  );
}
