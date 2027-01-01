"use client";

/**
 * 铺满一格的叠加面积图：坐标轴的字在图里。指着哪一刻由 SharedMoment 记着，同一页的几张一起画那条竖线；
 * 那一刻各层是多少写在格子的标题里（见 valueAt），不弹一块盖住图的提示。
 */
import { useMemo, type MouseEvent, type PointerEvent, type ReactNode } from "react";
import { clockText, seriesCrossesDays } from "@/lib/format/time";
import { areaGeometry } from "./area";
import { MarkLine } from "./MarkLine";
import { drawMarks, type MergedMarkText, type TimeMark } from "./marks";
import { useMoment } from "./shared-moment";
import { nearestIndex, type AxisScale, type TimePoint, type TimeSpan, type UsualBand } from "./timechart";
import { useMeasuredWidth } from "./useMeasuredWidth";

export interface AreaLayer {
  key: string;
  points: TimePoint[];
  /** 颜色由哪个样式定；不给时按 key（lay-…） */
  className?: string;
}

export interface AreaChartProps {
  layers: AreaLayer[];
  /** 另画的细线（如每格的最高、别的分位） */
  lines?: AreaLayer[];
  label: string;
  format: (v: number) => string;
  yMax?: number;
  scale?: AxisScale;
  span?: TimeSpan;
  /** 平时的范围，画成一条横带；参考线（如目标），画成虚线。是什么写在图例里 */
  band?: UsualBand;
  refValue?: number;
  marks?: TimeMark[];
  mergedMark?: MergedMarkText;
  height?: number;
  empty: ReactNode;
}

export function AreaChart({ layers, lines, label, format, yMax, scale, span, band, refValue, marks = [], mergedMark, height = 132, empty }: AreaChartProps) {
  const [box, width] = useMeasuredWidth();
  const { at, setAt, hold } = useMoment();
  const [from, to] = [span?.from, span?.to];
  const [low, high] = [band?.low, band?.high];
  const g = useMemo(() => areaGeometry(layers.map((l) => l.points), width, height, {
    yMax, scale, lines: lines?.map((l) => l.points), span: from === undefined || to === undefined ? undefined : { from, to },
    band: low === undefined || high === undefined ? undefined : { low, high }, ref: refValue,
  }), [layers, lines, width, height, yMax, scale, from, to, low, high, refValue]);
  const withDate = seriesCrossesDays(g ? [Math.min(from ?? Infinity, g.times[0]), Math.max(to ?? -Infinity, g.times[g.times.length - 1])] : []);
  const x = g && at !== null ? g.xAt(at) : null;
  const timeAt = (e: MouseEvent<SVGSVGElement>) => g!.times[nearestIndex(g!.xs.map((v) => ({ x: v })), e.nativeEvent.offsetX)];
  const point = (e: PointerEvent<SVGSVGElement>) => setAt(timeAt(e));
  return (
    <div className="chart mg-area" ref={box} role="img" aria-label={label} style={{ minHeight: height }}>
      {!g ? (
        width > 0 && <div className="empty">{empty}</div>
      ) : (
        <svg width={width} height={height} onPointerDown={point} onPointerMove={point} onPointerLeave={() => setAt(null)} onClick={hold && ((e) => hold(timeAt(e)))}>
          {g.band && <rect className="ar-band" x={0} y={g.band.top} width={width} height={Math.max(g.band.bottom - g.band.top, 1)} />}
          {layers.map((l, i) => <path key={l.key} className={`ar ${l.className ?? `lay-${l.key}`}`} d={g.areas[i]} />)}
          <path className={`ar-top lay-${layers[layers.length - 1].key}`} d={g.top} />
          {g.lines.map((d, i) => d && <path key={lines![i].key} className={`ar-line ln-${lines![i].key}`} d={d} />)}
          {g.refY !== null && <line className="th" x1={0} x2={width} y1={g.refY} y2={g.refY} />}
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
          {drawMarks(marks, g.xAt, mergedMark, width).map((m, i) => <MarkLine key={i} mark={m} top={4} bottom={g.bottom} />)}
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
