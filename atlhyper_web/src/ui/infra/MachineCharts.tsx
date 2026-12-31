"use client";

/**
 * 一台机器的几张叠加面积图：CPU 用在哪、内存、网络收发、磁盘读写、温度、内存压力、系统盘用了多少。集群里的节点与不在 K8s 里的机器同一套，
 * 历史由各自的页取了给进来，时间范围跟着顶栏。指着哪一刻，几张图与标题里的数一起看那一刻；这一段没有数的不占一格。
 */
import { useMemo } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { NicDropMark } from "@/api/node-metrics";
import type { NodeChartBaseline, Point } from "@/types/node-metrics";
import { useI18n } from "@/i18n/context";
import { AreaChart } from "@/ui/charts/AreaChart";
import { valueAt } from "@/ui/charts/area";
import { useMoment } from "@/ui/charts/shared-moment";
import { fill } from "@/ui/format/template";
import { useUiRange, useUiRangeSpan, type UiRange } from "@/ui/hooks/useUiRange";
import { Card, Empty } from "@/ui/primitives/layout";
import { LoadFailed } from "@/ui/states/LoadFailed";
import { NoTelemetry, useNoTelemetry } from "@/ui/states/NoTelemetry";
import { StaleMark } from "@/ui/states/Stale";
import { chartSeries, type ChartKey, type ChartSeries } from "./chart-series";
import type { NodeGauges } from "./gauge-text";
import { Tile, Tiles } from "./Tile";
import { bitsRate, bytesRate, celsius, figureText, percent, type Figure } from "./units";

const PRESET_HOURS = { "15m": 1, "1h": 1, "24h": 24, "7d": 168 } as const;

/** 顶栏的时间范围 → 历史接口的小时数（自定义范围按跨度取整，最多 7 天） */
export function rangeHours(range: UiRange): number {
  if (range.kind === "preset") return PRESET_HOURS[range.preset];
  const hours = Math.ceil((Date.parse(range.to) - Date.parse(range.from)) / 3_600_000);
  return Math.min(Math.max(hours, 1), 168);
}

export function useRangeHours(): number {
  const [range] = useUiRange();
  return rangeHours(range);
}

/** 一段历史：各条曲线、网卡断开过的时刻 */
export interface NodeHistory {
  series: Record<string, Point[]>;
  nicDrops: NicDropMark[];
}

const PERCENT = { format: percent, yMax: 100 };
const DRAW: Record<ChartKey, { format: (v: number) => Figure; yMax?: number; scale?: "binary" }> = {
  cpu: PERCENT, memory: PERCENT, memPressure: PERCENT, disk: PERCENT, temp: { format: celsius }, network: { format: bitsRate }, diskIO: { format: bytesRate, scale: "binary" },
};

export function MachineCharts({ history, baselines, absent, lacks = [] }: { history: UseQueryResult<NodeHistory>; baselines?: NodeChartBaseline[]; absent?: NodeGauges["absent"]; /** 这种系统上没有的，页面另说 */ lacks?: string[] }) {
  const { t } = useI18n();
  const s = t.ui.infra.node.charts;
  const noTelemetry = useNoTelemetry();
  const charts = useMemo(() => chartSeries(history.data?.series ?? {}), [history.data]);
  // 还在取、没取到、真的没有数据是三回事
  const loaded = history.data !== undefined && !history.isError;
  const shown = loaded ? charts.filter((c) => c.total.length > 1) : charts;
  const none = loaded ? charts.filter((c) => c.total.length <= 1 && !lacks.includes(c.key) && !absent?.some((a) => a.key === c.key)) : []; // 仪表那里说过取不到的不再说
  if (noTelemetry || history.isError || shown.length === 0) {
    return <Card className="c12">{noTelemetry ? <NoTelemetry /> : history.isError ? <LoadFailed query={history} /> : <Empty>{s.empty}</Empty>}</Card>;
  }
  const learning = baselines?.find((b) => b.chart === "memPressure" && b.learning);
  return (
    <div className="c12 mg">
      <StaleMark signal="metrics">
        <Tiles className="plots">
          {shown.map((c) => <ChartTile key={c.key} chart={c} drops={history.data?.nicDrops ?? []} note={c.key === "memPressure" && learning ? fill(s.learning, { n: learning.samples, of: learning.learnAfter }) : ""} />)}
        </Tiles>
      </StaleMark>
      {none.length > 0 && <p className="mg-no">{fill(s.none, { what: none.map((c) => s.titles[c.key]).join(t.ui.join.list) })}</p>}
    </div>
  );
}

function ChartTile({ chart: c, drops, note }: { chart: ChartSeries; drops: NicDropMark[]; note: string }) {
  const { t } = useI18n();
  const s = t.ui.infra.node.charts;
  const span = useUiRangeSpan();
  const { at } = useMoment();
  const { format, ...axis } = DRAW[c.key];
  const say = (points: ChartSeries["total"]) => {
    const v = valueAt(points, at);
    return v === undefined ? "—" : figureText(format(v));
  };
  const marks = c.key === "network" ? drops.map((d) => ({ t: Date.parse(d.at), label: fill(t.ui.infra.nic.mark, { nic: d.nic, n: d.times }) })) : [];
  const split = c.layers.length > 1;
  const peak = useMemo(() => [{ key: "peak", points: c.line }], [c.line]);
  return (
    <Tile className={`plot m-${c.key}`} title={s.titles[c.key]} aside={<strong>{say(c.total)}</strong>}>
      <p className="lg">
        {split && c.layers.map((l) => <span key={l.key} className={`lay-${l.key}`}><i />{s.layers[l.key]} <em>{say(l.points)}</em></span>)}
        {!split && <span>{s.subs[c.key]}</span>}
        {c.line.length > 1 && <span className="peak"><i />{s.peak} <em>{say(c.line)}</em></span>}
        {marks.length > 0 && <span>{s.networkMarks}</span>}
        {note && <span>{note}</span>}
      </p>
      <AreaChart layers={c.layers} lines={peak} label={s.titles[c.key]} format={(v) => figureText(format(v))} {...axis} span={span} marks={marks} empty={t.ui.states.loading} />
    </Tile>
  );
}
