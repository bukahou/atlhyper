"use client";

/**
 * 主控存着的历史的图：每格一个点，线是平均，淡的一条带是最低到最高；没有数的格子断开，还没有数的那一截压一层灰。
 * 指着哪一格由 SharedMoment 记着（记那一格的起点），下面写那一格从什么时候起、多长；三个数写在格子的标题与图例里。
 */
import { useMemo, type PointerEvent, type ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";
import { shortDate, shortDateTime, windowText } from "@/ui/format/time";
import { useNow } from "@/ui/hooks/useNow";
import { historyGeometry, type HistoryCell } from "./history";
import { MarkLine } from "./MarkLine";
import { drawMarks, type MergedMarkText, type TimeMark } from "./marks";
import { useMoment } from "./shared-moment";
import type { AxisScale, TimeSpan } from "./timechart";
import { useMeasuredWidth } from "./useMeasuredWidth";

export interface HistoryLine {
  /** 颜色按它定（lay-…；细线是 ln-…） */
  key: string;
  cells: HistoryCell[];
  /** 另画的细线（如别的分位），没有带 */
  thin?: boolean;
}

export interface HistoryChartProps {
  lines: HistoryLine[];
  stepMs: number;
  span: TimeSpan;
  label: string;
  format: (v: number) => string;
  yMax?: number;
  scale?: AxisScale;
  marks?: TimeMark[];
  mergedMark?: MergedMarkText;
  height?: number;
  empty: ReactNode;
}

/** 坐标轴上那句话的一半有多宽：汉字、假名 11，其余 6.7（等宽字，11 像素） */
const halfWidth = (text: string) => [...text].reduce((w, c) => w + (c > "\u2e80" ? 11 : 6.7), 0) / 2;

export function HistoryChart({ lines, stepMs, span, label, format, yMax, scale, marks = [], mergedMark, height = 160, empty }: HistoryChartProps) {
  const { t } = useI18n();
  const now = useNow(60_000);
  const [box, width] = useMeasuredWidth();
  const { at, setAt } = useMoment();
  const { from, to } = span;
  const g = useMemo(() => historyGeometry(lines.map((l) => l.cells), width, height, { stepMs, span: { from, to }, yMax, scale }), [lines, width, height, stepMs, from, to, yMax, scale]);
  const point = (e: PointerEvent<SVGSVGElement>) => setAt(g!.cellAtX(e.nativeEvent.offsetX));
  const x = g && at !== null ? g.xAt(at) : null;
  const iso = (ms: number) => new Date(ms).toISOString();
  const said = x !== null && at !== null ? fill(t.ui.history.cell, { from: shortDateTime(iso(at), now), span: windowText(stepMs / 1000, t.ui.time.span) }) : "";
  const half = Math.min(halfWidth(said) + 4, width / 2);
  return (
    <div className="chart mg-area" ref={box} role="img" aria-label={label} style={{ minHeight: height }}>
      {!g ? (
        width > 0 && <div className="empty">{empty}</div>
      ) : (
        <svg width={width} height={height} onPointerDown={point} onPointerMove={point} onPointerLeave={() => setAt(null)}>
          {g.blankTo > 1 && <rect className="hs-blank" x={0} y={0} width={g.blankTo} height={g.bottom} />}
          {lines.map((l, i) => g.bands[i] && !l.thin && <path key={l.key} className={`hs-band lay-${l.key}`} d={g.bands[i]} />)}
          {lines.map((l, i) => <path key={l.key} className={l.thin ? `ar-line ln-${l.key}` : `ar-top lay-${l.key}`} d={g.lines[i]} />)}
          {g.yTicks.map((k) => (
            <g key={k.v}>
              <line className="gl" x1={0} x2={width} y1={k.y} y2={k.y} />
              <text className="ar-t" x={8} y={k.y + 13}>{format(k.v)}</text>
            </g>
          ))}
          <line className="gl z" x1={0} x2={width} y1={g.bottom} y2={g.bottom} />
          {g.xTicks.map((k) => (
            <text key={k.t} className="xl" x={k.x} y={height - 5} textAnchor="middle">{shortDate(iso(k.t), now)}</text>
          ))}
          {drawMarks(marks, g.xOf, mergedMark, width).map((m, i) => <MarkLine key={i} mark={m} top={4} bottom={g.bottom} />)}
          {x !== null && (
            <g className="ar-at">
              <line x1={x} x2={x} y1={0} y2={g.bottom} />
              <text className="xl" x={Math.min(Math.max(x, half), width - half)} y={height - 5} textAnchor="middle">{said}</text>
            </g>
          )}
        </svg>
      )}
    </div>
  );
}
