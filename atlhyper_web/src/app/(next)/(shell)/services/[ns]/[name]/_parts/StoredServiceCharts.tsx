"use client";

/**
 * 服务 90 天、1 年的三张图：每小时的请求、失败、耗时。标题里的数是整段合起来的（后端给），指着哪一格三张一起换成那一格的；
 * 请求的淡带是那天最少到最多的一小时，耗时的淡带顶上是那天最慢的一小时：坏了一小时的那天，整天的 P95 看不出来。
 */
import { useMemo, type ReactNode } from "react";
import type { ServiceHistory } from "@/api/observe-apm";
import { useI18n } from "@/i18n/context";
import { cellAt, drawnSpan, type HistoryCell } from "@/ui/charts/history";
import { HistoryChart, type HistoryLine } from "@/ui/charts/HistoryChart";
import { HistoryNote } from "@/ui/charts/HistoryNote";
import type { MergedMarkText, TimeMark } from "@/ui/charts/marks";
import { SharedMoment, useMoment } from "@/ui/charts/shared-moment";
import { compactNumber, grouped, msText, percentText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { clockText } from "@/lib/format/time";
import { Tile, Tiles } from "@/ui/infra/Tile";
import { Card, Empty } from "@/ui/primitives/layout";
import { serviceHistoryCells } from "./service-history";

interface Props {
  history: ServiceHistory;
  /** 这个服务的颜色 */
  color: number;
  marks?: TimeMark[];
  mergedMark?: MergedMarkText;
  foot?: ReactNode;
}

const hourly = (v: number) => (v < 10 ? String(Math.round(v * 10) / 10) : compactNumber(Math.round(v)));
const errorText = (v: number) => `${percentText(v, 2)}%`;

export function StoredServiceCharts({ history: h, color, marks, mergedMark, foot }: Props) {
  const { t } = useI18n();
  const s = t.ui.services;
  const c = s.detail.charts;
  const x = t.ui.history;
  const cells = useMemo(() => serviceHistoryCells(h.points), [h.points]);
  const latency = useMemo<HistoryLine[]>(() => [{ key: "p95", cells: cells.p95 }, { key: "p50", cells: cells.p50, thin: true }, { key: "p99", cells: cells.p99, thin: true }], [cells]);
  const requests = useMemo<HistoryLine[]>(() => [{ key: "rps", cells: cells.requests }], [cells]);
  const error = useMemo<HistoryLine[]>(() => [{ key: "error", cells: cells.error }], [cells]);
  const { total, stepSeconds, start, end } = h;
  if (!total?.requests || !stepSeconds || !start || !end) return <Card className="c12"><Empty>{x.noRequests}</Empty></Card>;
  const shared = { stepMs: stepSeconds * 1000, span: drawnSpan(start, end, h.dataFrom, stepSeconds * 1000), marks, mergedMark, empty: x.noRequests };
  const ms = (v: number) => msText(v, s.units);
  const slowest = new Map(h.points.flatMap((p) => (p.slowestHour ? [[Date.parse(p.timestamp), p.slowestHour] as const] : [])));
  return (
    <div className={`c12 mg svc-plots hue${color}`}>
      <HistoryNote of="service" start={start} end={end} dataFrom={h.dataFrom} stepSeconds={stepSeconds} />
      <SharedMoment>
        <Tiles className="plots">
          <Plot {...shared} name="rps" title={x.titles.requests} whole={fill(x.requests, { n: grouped(total.requests) })} lines={requests} format={hourly}
            band={(cell) => cell.lo !== undefined && cell.hi !== undefined && fill(x.fewestMost, { fewest: hourly(cell.lo), most: hourly(cell.hi) })} />
          <Plot {...shared} name={total.errorCount > 0 ? "error" : "none"} title={c.error} whole={total.successRate === undefined ? "—" : errorText((1 - total.successRate) * 100)} lines={error} format={errorText} />
          <Plot {...shared} name="latency" title={c.latency} whole={total.p95Ms === undefined ? "—" : ms(total.p95Ms)} lines={latency} format={ms} wholeOf={{ p50: total.p50Ms, p99: total.p99Ms }}
            band={(cell) => {
              const hour = slowest.get(cell.t);
              return hour && fill(x.slowest, { time: clockText(Date.parse(hour.at), false), ms: ms(hour.p95Ms) });
            }} />
        </Tiles>
      </SharedMoment>
      {foot}
    </div>
  );
}

interface PlotProps {
  name: string;
  title: string;
  /** 整段时间的那个数 */
  whole: string;
  lines: HistoryLine[];
  /** 细线整段的数，键同 lines */
  wholeOf?: Record<string, number | undefined>;
  format: (v: number) => string;
  /** 指着的那一格的淡带说的是什么 */
  band?: (cell: HistoryCell) => ReactNode;
  stepMs: number;
  span: { from: number; to: number };
  marks?: TimeMark[];
  mergedMark?: MergedMarkText;
  empty: string;
}

function Plot({ name, title, whole, lines, wholeOf, format, band, ...chart }: PlotProps) {
  const { t } = useI18n();
  const x = t.ui.history;
  const { at } = useMoment();
  const [main, ...thin] = lines;
  const cell = at === null ? undefined : cellAt(main.cells, at, chart.stepMs);
  const said = (l: HistoryLine) => (at === null ? wholeOf?.[l.key] : cellAt(l.cells, at, chart.stepMs)?.v);
  const text = (v: number | undefined) => (v === undefined ? "—" : format(v));
  const bandText = cell && band?.(cell);
  return (
    <Tile className={`plot svc-${name}`} title={title} aside={<><strong>{at === null ? whole : text(cell?.v)}</strong>{at === null && <span>{x.overall}</span>}</>}>
      <p className="lg">
        {thin.map((l) => <span key={l.key} className={`ln-${l.key}`}><i />{l.key.toUpperCase()} <em>{text(said(l))}</em></span>)}
        {bandText && <span className="band-key"><i />{bandText}</span>}
        {cell?.hours !== undefined && <span>{fill(x.partial, { n: cell.hours })}</span>}
      </p>
      <HistoryChart {...chart} lines={lines} label={title} format={format} />
    </Tile>
  );
}
