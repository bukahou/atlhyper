"use client";

/**
 * 铺满一格的叠加面积图：坐标轴的字在图里。指着哪一刻由 SharedMoment 记着，同一页的几张一起画那条竖线；
 * 那一刻各层是多少写在格子的标题里（见 valueAt），不弹一块盖住图的提示。
 */
import { useMemo, type PointerEvent, type ReactNode } from "react";
import { clockText, seriesCrossesDays } from "@/ui/format/time";
import { areaGeometry } from "./area";
import type { TimeMark } from "./marks";
import { useMoment } from "./shared-moment";
import { nearestIndex, type AxisScale, type TimePoint, type TimeSpan } from "./timechart";
import { useMeasuredWidth } from "./useMeasuredWidth";

export interface AreaLayer {
  key: string;
  points: TimePoint[];
}

export function AreaChart({ layers, line, label, format, yMax, scale, span, marks = [], height = 132, empty }: { layers: AreaLayer[]; line?: TimePoint[]; label: string; format: (v: number) => string; yMax?: number; scale?: AxisScale; span?: TimeSpan; marks?: TimeMark[]; height?: number; empty: ReactNode }) {
  const [box, width] = useMeasuredWidth();
  const { at, setAt } = useMoment();
  const [from, to] = [span?.from, span?.to];
  const g = useMemo(() => areaGeometry(layers.map((l) => l.points), width, height, { yMax, scale, line, span: from === undefined || to === undefined ? undefined : { from, to } }), [layers, line, width, height, yMax, scale, from, to]);
  const withDate = seriesCrossesDays(g ? [Math.min(from ?? Infinity, g.times[0]), Math.max(to ?? -Infinity, g.times[g.times.length - 1])] : []);
  const x = g && at !== null ? g.xAt(at) : null;
  const point = (e: PointerEvent<SVGSVGElement>) => g && setAt(g.times[nearestIndex(g.xs.map((v) => ({ x: v })), e.nativeEvent.offsetX)]);
  return (
    <div className="chart mg-area" ref={box} role="img" aria-label={label} style={{ minHeight: height }}>
      {!g ? (
        width > 0 && <div className="empty">{empty}</div>
      ) : (
        <svg width={width} height={height} onPointerDown={point} onPointerMove={point} onPointerLeave={() => setAt(null)}>
          {layers.map((l, i) => <path key={l.key} className={`ar lay-${l.key}`} d={g.areas[i]} />)}
          <path className={`ar-top lay-${layers[layers.length - 1].key}`} d={g.top} />
          {g.line && <path className="ar-line" d={g.line} />}
          {g.yTicks.map((k) => (
            <g key={k.v}>
              <line className="gl" x1={0} x2={width} y1={k.y} y2={k.y} />
              <text className="ar-t" x={8} y={k.y + 13}>{format(k.v)}</text>
            </g>
          ))}
          <line className="gl z" x1={0} x2={width} y1={g.bottom} y2={g.bottom} />
          {g.xTicks.map((k) => (
            <text key={k.t} className="xl" x={k.x} y={height - 5} textAnchor="middle">{clockText(k.t, withDate)}</text>
          ))}
          {marks.map((m) => {
            const mx = g.xAt(m.t);
            return mx === null ? null : (
              <g key={`${m.t}/${m.label}`} className="rel" aria-label={m.label}>
                <title>{m.label}</title>
                <line x1={mx} x2={mx} y1={4} y2={g.bottom} />
                <path d={`M${mx - 5},2L${mx + 5},2L${mx},9Z`} />
                <rect className="rh" x={mx - 6} y={0} width={12} height={g.bottom} />
              </g>
            );
          })}
          {x !== null && at !== null && (
            <g className="ar-at">
              <line x1={x} x2={x} y1={0} y2={g.bottom} />
              <text className="xl" x={Math.min(Math.max(x, withDate ? 40 : 20), width - (withDate ? 40 : 20))} y={height - 5} textAnchor="middle">{clockText(at, withDate)}</text>
            </g>
          )}
        </svg>
      )}
    </div>
  );
}
