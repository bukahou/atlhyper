"use client";

/**
 * 概览的三张图：请求量、错误率、延迟（P95 为主线，P50 / P99 为细线，目标为虚线）。数据是详情接口给的最近 1 小时、每分钟一点；
 * 目标取转到这个服务的域名里最紧的 P95 目标（后端算）。
 */
import type { ServiceDetailView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { ChartCard, TimeChart } from "@/ui/charts/TimeChart";
import type { TimePoint } from "@/ui/charts/timechart";
import { msText, rpsText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";

export function ServiceCharts({ series, latencyTarget }: { series: ServiceDetailView["series"]; latencyTarget: ServiceDetailView["latencyTarget"] }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const c = s.detail.charts;
  const at = series.at.map((x) => Date.parse(x));
  const pts = (values: number[]): TimePoint[] => values.map((v, i) => ({ t: at[i], v }));
  const last = (values: number[]) => (values.length > 0 ? values[values.length - 1] : undefined);
  const rps = (v: number) => rpsText(v, s.units.perSec);
  const pct = (v: number) => `${Number(v.toFixed(2))}%`;
  const ms = (v: number) => msText(v, s.units);
  const card = (key: string, title: string, sub: string, values: number[], format: (v: number) => string, yMax?: number) => {
    const v = last(values);
    return (
      <ChartCard key={key} className="c4" title={title} sub={sub} value={v === undefined ? undefined : format(v)}>
        <TimeChart points={pts(values)} yMax={yMax} format={format} label={title} empty={c.empty} />
      </ChartCard>
    );
  };
  return (
    <>
      {card("rps", c.rps, c.rpsSub, series.rps, rps)}
      {card("error", c.error, c.errorSub, series.errorPct, pct)}
      <ChartCard key="latency" className="c4" title={c.latency} sub={c.latencySub} value={last(series.p95Ms) === undefined ? undefined : ms(last(series.p95Ms) ?? 0)}>
        <TimeChart
          points={pts(series.p95Ms)}
          format={ms}
          label="P95"
          empty={c.empty}
          extra={[
            { label: "P50", points: pts(series.p50Ms) },
            { label: "P99", points: pts(series.p99Ms) },
          ]}
          refLine={latencyTarget ? { value: latencyTarget.p95Ms, label: fill(c.target, { ms: ms(latencyTarget.p95Ms) }) } : undefined}
        />
      </ChartCard>
    </>
  );
}
