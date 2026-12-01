"use client";

/**
 * 概览的三张图：请求量、错误率、延迟（P95）。数据是详情接口给的最近 1 小时、每分钟一点。
 */
import type { ServiceDetailView } from "@/api/observe-services";
import { useI18n } from "@/i18n/context";
import { ChartCard, TimeChart } from "@/ui/charts/TimeChart";
import type { TimePoint } from "@/ui/charts/timechart";
import { msText, rpsText } from "@/ui/format/number";

export function ServiceCharts({ series }: { series: ServiceDetailView["series"] }) {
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
      {card("latency", c.latency, c.latencySub, series.p95Ms, ms)}
    </>
  );
}
