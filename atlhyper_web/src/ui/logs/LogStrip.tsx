"use client";

/**
 * 细细一条柱图：什么时候多、什么时候有错（有错的格子标红）。拖一段就只看那一段。
 * 数都来自后端：points 按时间一点一行。没有日志时不占地方，由下面的列表说没有。
 */
import { useRef, useState } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { LogHistogramResult } from "@/types/model/log";
import { useI18n } from "@/i18n/context";
import { grouped } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { rowTime } from "@/lib/format/time";
import { QueryBlock } from "@/ui/states/QueryBlock";
import { pickedSpan, stripBars } from "./strip";

export function LogStrip({ query, withDate, onPick }: { query: UseQueryResult<LogHistogramResult>; withDate: boolean; onPick: (span: { from: string; to: string }) => void }) {
  const s = useI18n().t.ui.logs;
  return (
    <div className="c12 log-strip">
      <QueryBlock signal="logs" query={query} requireCluster skeletonLines={1}>
        {(d) => (d.points === undefined ? <p className="mut2 sm">{s.chart.oldAgent}</p> : d.points.length === 0 ? null : <Bars data={d} withDate={withDate} onPick={onPick} />)}
      </QueryBlock>
    </div>
  );
}

function Bars({ data, withDate, onPick }: { data: LogHistogramResult; withDate: boolean; onPick: (span: { from: string; to: string }) => void }) {
  const s = useI18n().t.ui.logs;
  const box = useRef<HTMLDivElement>(null);
  const [drag, setDrag] = useState<[number, number] | null>(null);
  const points = data.points ?? [];
  const bars = stripBars(points);
  const at = (x: number) => {
    const r = box.current!.getBoundingClientRect();
    return Math.max(0, Math.min(points.length - 1, Math.floor(((x - r.left) / r.width) * points.length)));
  };
  const lit = (i: number) => drag !== null && i >= Math.min(...drag) && i <= Math.max(...drag);
  return (
    <>
      <div
        ref={box}
        className={`strip${drag ? " dragging" : ""}`}
        role="img"
        aria-label={s.chart.title}
        onPointerDown={(e) => {
          if (e.button !== 0) return;
          e.currentTarget.setPointerCapture(e.pointerId);
          setDrag([at(e.clientX), at(e.clientX)]);
        }}
        onPointerMove={(e) => drag && setDrag([drag[0], at(e.clientX)])}
        onPointerCancel={() => setDrag(null)}
        onPointerUp={() => {
          const span = drag && pickedSpan(points.map((p) => p.timestamp), drag, data.window?.to, data.intervalMs);
          setDrag(null);
          if (span) onPick(span);
        }}
      >
        {bars.map((b, i) => (
          <i key={points[i].timestamp} className={lit(i) ? "on" : undefined} title={fill(b.error > 0 ? s.chart.barWithErrors : s.chart.bar, { at: rowTime(points[i].timestamp, withDate), n: grouped(b.total), errors: grouped(b.error) })}>
            <u style={{ height: `${b.height}%` }}>{b.error > 0 && <em style={{ height: `${b.errorShare}%` }} />}</u>
          </i>
        ))}
      </div>
      <p className="strip-ax">
        <span>{rowTime(points[0].timestamp, withDate)}</span>
        <span>{s.chart.drag}</span>
        {data.window && <span>{rowTime(data.window.to, withDate)}</span>}
      </p>
    </>
  );
}
