"use client";

/**
 * 概览的三张图：请求量、错误率、延迟（P95 为主线，P50 / P99 为细线，目标为虚线）。数据是详情接口给的、与顶栏同一个时间窗的分桶曲线
 * （每点是那一桶里的请求，桶长后端给）；目标取转到这个服务的域名里最紧的 P95 目标（后端算）。
 * 延迟图上的带是 P99 平时的范围（基线里只有 P99，后端算好上下沿）；还在学时不画，图头写还在学。
 */
import type { ServiceDetailView } from "@/api/observe-services";
import { useUiRangeSpan } from "@/ui/hooks/useUiRange";
import { useI18n } from "@/i18n/context";
import { ChartCard, TimeChart, type TimeMark } from "@/ui/charts/TimeChart";
import { drawableBand, type TimePoint } from "@/ui/charts/timechart";
import { msText, rpsText } from "@/ui/format/number";
import { fill } from "@/ui/format/template";
import { windowText } from "@/ui/format/time";

/** marks：三张图上同一组竖标记（发布） */
export function ServiceCharts({ series, latencyTarget, marks = [] }: { series: ServiceDetailView["series"]; latencyTarget: ServiceDetailView["latencyTarget"]; marks?: TimeMark[] }) {
  const { t } = useI18n();
  const s = t.ui.services;
  const c = s.detail.charts;
  const at = series.at.map((x) => Date.parse(x));
  const span = useUiRangeSpan();
  const pts = (values: number[]): TimePoint[] => values.map((v, i) => ({ t: at[i], v }));
  const last = (values: number[]) => (values.length > 0 ? values[values.length - 1] : undefined);
  const rps = (v: number) => rpsText(v, s.units.perSec);
  const pct = (v: number) => `${Number(v.toFixed(2))}%`;
  const ms = (v: number) => msText(v, s.units);
  const step = fill(c.step, { step: windowText(series.stepSeconds, t.ui.time.span) });
  const p99Band = drawableBand(series.p99Band);
  const learning = series.p99Band?.learning ? ` · ${fill(s.detail.abnormal.learning, { n: series.p99Band.samples, of: series.p99Band.learnAfter })}` : "";
  const card = (key: string, title: string, sub: string, values: number[], format: (v: number) => string, yMax?: number) => {
    const v = last(values);
    return (
      <ChartCard key={key} className="c4" signal="traces" title={title} sub={`${sub} · ${step}`} value={v === undefined ? undefined : format(v)}>
        <TimeChart span={span} points={pts(values)} yMax={yMax} format={format} label={title} empty={c.empty} marks={marks} />
      </ChartCard>
    );
  };
  return (
    <>
      {card("rps", c.rps, c.rpsSub, series.rps, rps)}
      {card("error", c.error, c.errorSub, series.errorPct, pct)}
      <ChartCard key="latency" className="c4" signal="traces" title={c.latency} sub={`${c.latencySub} · ${step}${learning}`} value={last(series.p95Ms) === undefined ? undefined : ms(last(series.p95Ms) ?? 0)}>
        <TimeChart
          span={span}
          points={pts(series.p95Ms)}
          format={ms}
          label="P95"
          empty={c.empty}
          extra={[
            { label: "P50", points: pts(series.p50Ms) },
            { label: "P99", points: pts(series.p99Ms) },
          ]}
          refLine={latencyTarget ? { value: latencyTarget.p95Ms, label: fill(c.target, { ms: ms(latencyTarget.p95Ms) }) } : undefined}
          band={p99Band ? { ...p99Band, label: c.p99Band } : undefined}
          marks={marks}
        />
      </ChartCard>
    </>
  );
}
