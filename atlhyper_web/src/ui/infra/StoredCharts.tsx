"use client";

/**
 * 一台机器 90 天、1 年的几张图（节点与外面的机器同一套）：每格的平均是线，最低到最高是淡的一条带，几块盘、几个分区各画各的。
 * 指着哪一格，几张一起写那一格的平均、最低、最高；没有指着时写最近一格的。
 */
import { useMemo } from "react";
import type { NicDropMark } from "@/api/node-metrics";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format/number";
import type { StoredHistory } from "@/types/node-metrics";
import { cellAt, drawnSpan } from "@/ui/charts/history";
import { HistoryChart, type HistoryLine } from "@/ui/charts/HistoryChart";
import { HistoryNote } from "@/ui/charts/HistoryNote";
import { useMoment } from "@/ui/charts/shared-moment";
import { fill } from "@/lib/format/template";
import { Card, Empty } from "@/ui/primitives/layout";
import { StaleMark } from "@/ui/states/Stale";
import { storedCharts, type StoredChart, type StoredKind } from "./stored-charts";
import { Tile, Tiles } from "./Tile";
import { bitsRate, bytesRate, celsius, figureText, percent } from "./units";

const percentText = (v: number) => figureText(percent(v));
const DRAW: Record<StoredKind, { format: (v: number) => string; yMax?: number; scale?: "binary" }> = {
  cpu: { format: percentText, yMax: 100 }, memory: { format: percentText, yMax: 100 }, mount: { format: percentText, yMax: 100 }, temp: { format: (v) => figureText(celsius(v)) },
  network: { format: (v) => figureText(bitsRate(v)) }, diskIO: { format: (v) => figureText(bytesRate(v)), scale: "binary" }, load: { format: (v) => String(Math.round(v * 10) / 10) },
};

export function StoredCharts({ history, drops }: { history: StoredHistory; drops: NicDropMark[] }) {
  const { t } = useI18n();
  const charts = useMemo(() => storedCharts(history), [history]);
  if (charts.length === 0) return <Card className="c12"><Empty>{t.ui.history.none}</Empty></Card>;
  return (
    <div className="c12 mg">
      <HistoryNote of="machine" {...history} />
      <StaleMark signal="metrics">
        <Tiles className="plots">
          {charts.map((c) => <StoredTile key={c.id} chart={c} history={history} drops={c.kind === "network" ? drops : []} />)}
        </Tiles>
      </StaleMark>
    </div>
  );
}

function StoredTile({ chart: c, history, drops }: { chart: StoredChart; history: StoredHistory; drops: NicDropMark[] }) {
  const { t } = useI18n();
  const h = t.ui.history;
  const s = t.ui.infra.node.charts;
  const { at } = useMoment();
  const stepMs = history.stepSeconds * 1000;
  const { format, ...axis } = DRAW[c.kind];
  const title = c.kind === "mount" ? fill(h.titles.mount, { mount: c.name }) : c.name ? fill(h.titles.disk, { device: c.name }) : c.kind === "load" ? h.titles.load : s.titles[c.kind];
  const one = c.lines.length === 1;
  const now = c.lines.map((l) => ({ line: l, cell: cellAt(l.cells, at, stepMs) }));
  // 今天多半不满一天：没有指着图时不说，标题旁写着是最近一天
  const hours = at === null ? undefined : now.find(({ cell }) => cell?.hours !== undefined)?.cell?.hours;
  return (
    <Tile
      className={`plot m-${c.kind === "mount" ? "disk" : c.kind}`} title={title}
      aside={<>{one && <strong>{now[0].cell ? format(now[0].cell.v) : "—"}</strong>}<span>{at === null ? h.latest[stepMs >= 86400_000 ? "day" : "hour"] : h.average}</span></>}
    >
      <p className="lg">
        {now.map(({ line, cell }) => <Said key={line.key} line={line} name={one ? "" : s.layers[line.key]} cell={cell} format={format} />)}
        {hours !== undefined && <span>{fill(h.partial, { n: hours })}</span>}
        {c.totalBytes !== undefined && <span>{fill(h.size, { size: formatBytes(c.totalBytes) })}</span>}
        {drops.length > 0 && <span>{s.networkMarks}</span>}
      </p>
      <HistoryChart
        lines={c.lines} stepMs={stepMs} span={drawnSpan(history.start, history.end, history.dataFrom, stepMs)} label={title} format={format} {...axis}
        marks={drops.map((d) => ({ t: Date.parse(d.at), label: fill(t.ui.infra.nic.mark, { nic: d.nic, n: d.times }) }))} empty={h.none}
      />
    </Tile>
  );
}

/** 一条线在那一格的数：只有一条时平均写在标题那一行，这里只写最低与最高 */
function Said({ line, name, cell, format }: { line: HistoryLine; name: string; cell: ReturnType<typeof cellAt>; format: (v: number) => string }) {
  const { t } = useI18n();
  const h = t.ui.history;
  const ends = cell?.lo !== undefined && cell.hi !== undefined ? { lo: format(cell.lo), hi: format(cell.hi) } : null;
  if (!name) return <span className="band-key"><i />{ends ? fill(h.lowHigh, ends) : "—"}</span>;
  return (
    <span className="hs-said">
      <span className={`lay-${line.key}`}><i />{name} <em>{cell ? format(cell.v) : "—"}</em></span>
      {ends && <span>{fill(t.ui.join.paren, { text: fill(h.between, ends) })}</span>}
    </span>
  );
}
