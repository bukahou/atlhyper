"use client";

/**
 * 时间折线图（一条线 + 面积）：量出容器宽度后按像素画，文字不变形；悬停显示竖线、圆点和时间与数值。
 */
import { useId, useState, type ReactNode } from "react";
import { clockText, seriesCrossesDays } from "@/lib/format/time";
import { nearestIndex, timeChartGeometry, type AxisScale, type TimeSpan, type TimeChartGeometry, type TimePoint } from "./timechart";
import { MarkLine } from "./MarkLine";
import { drawMarks, type DrawnMark, type TimeMark } from "./marks";
import { useMeasuredWidth } from "./useMeasuredWidth";

const HEIGHT = 170;
/** 四个带日期的刻度至少要这么宽 */
const DATED_TICKS_WIDTH = 360;

/** 头、中、尾三个刻度 */
function threeTicks(g: TimeChartGeometry): { t: number; x: number }[] {
  const first = g.xTicks[0];
  const last = g.xTicks[g.xTicks.length - 1];
  return [first, { t: (first.t + last.t) / 2, x: (first.x + last.x) / 2 }, last];
}


/**
 * refLine：一条虚线参考线（如上限、目标），标签写在线的右端上方。
 * span：所看的那一段时间，横轴照它画；主控刚启动只有几秒数据时，四个刻度才不会是同一个时刻
 * breakMs：相邻两点隔得比它还久时断开（中间没有数的那几天）
 */
export function TimeChart({ points, yMax, format, label, empty, refLine, marks = [], scale, span, breakMs }: { points: TimePoint[]; yMax?: number; format: (v: number) => string; label: string; empty: ReactNode; refLine?: { value: number; label: string }; marks?: TimeMark[]; scale?: AxisScale; span?: TimeSpan; breakMs?: number }) {
  const [box, width] = useMeasuredWidth();
  const [hover, setHover] = useState<number | null>(null);
  const gid = useId();
  const g = timeChartGeometry(points, width, HEIGHT, yMax, refLine?.value, scale, span, breakMs);
  // 跨天的范围（如 7 天）刻度与提示带日期
  const withDate = seriesCrossesDays([...(span ? [span.from, span.to] : []), ...points.map((p) => p.t)].sort((a, b) => a - b));
  const clock = (t: number) => clockText(t, withDate);
  // 带日期的刻度长：图窄时四个写不下，改三个
  const xTicks = !g ? [] : withDate && g.plot.right - g.plot.left < DATED_TICKS_WIDTH ? threeTicks(g) : g.xTicks;

  const drawnMarks: DrawnMark[] = g ? drawMarks(marks, g.xAt, undefined, g.plot.right) : [];

  return (
    <div className={`chart${hover !== null ? " hov" : ""}`} ref={box} role="img" aria-label={label}>
      {!g ? (
        width > 0 && <div className="empty">{empty}</div>
      ) : (
        <>
          <svg width={width} height={HEIGHT} onMouseMove={(e) => setHover(nearestIndex(g.coords, e.nativeEvent.offsetX))} onMouseLeave={() => setHover(null)}>
            <defs>
              <linearGradient id={gid} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0" style={{ stopColor: "var(--series)", stopOpacity: 0.25 }} />
                <stop offset="1" style={{ stopColor: "var(--series)", stopOpacity: 0 }} />
              </linearGradient>
            </defs>
            {g.yTicks.map((t, i) => (
              <g key={i}>
                <line className={`gl${i === 0 ? " z" : ""}`} x1={g.plot.left} x2={g.plot.right} y1={t.y} y2={t.y} />
                <text className="yl" x={g.plot.left - 6} y={t.y + 4} textAnchor="end">{format(t.v)}</text>
              </g>
            ))}
            {xTicks.map((t, i) => (
              <text key={i} className="xl" x={t.x} y={HEIGHT - 4} textAnchor={i === 0 ? "start" : i === xTicks.length - 1 ? "end" : "middle"}>{clock(t.t)}</text>
            ))}
            {refLine && g.refY !== null && (
              <line className="th" x1={g.plot.left} x2={g.plot.right} y1={g.refY} y2={g.refY} />
            )}
            <path d={g.area} fill={`url(#${gid})`} />
            <path className="ln" d={g.line} />
            {hover !== null && (
              <>
                <line className="ch" x1={g.coords[hover].x} x2={g.coords[hover].x} y1={g.plot.top} y2={g.plot.bottom} />
                <circle className="hd" cx={g.coords[hover].x} cy={g.coords[hover].y} r={4} />
              </>
            )}
            <rect className="hit" x={g.plot.left} y={g.plot.top} width={g.plot.right - g.plot.left} height={g.plot.bottom - g.plot.top} />
            {/* 竖标记画在悬停层上面：点得到 */}
            {drawnMarks.map((m, i) => <MarkLine key={i} mark={m} top={g.plot.top} bottom={g.plot.bottom} />)}
            {/* 线旁边的字：靠哪边写得下就写哪边 */}
            {drawnMarks.map((m) => m.text && (
              <text key={m.text} className="thl over rel-t" x={m.x + (m.x > width / 2 ? -10 : 10)} y={g.plot.top + 10} textAnchor={m.x > width / 2 ? "end" : "start"}>{m.text}</text>
            ))}
            {/* 参考线的说明画在最上面、带底色描边：不被曲线和竖标记穿过 */}
            {refLine && g.refLabelY !== null && (
              <text className="thl over" x={g.plot.right - 4} y={g.refLabelY} textAnchor="end">{refLine.label}</text>
            )}
          </svg>
          {hover !== null && (
            <div className="tt" style={{ left: Math.min(g.coords[hover].x + 14, width - 150), top: 0 }}>
              <b>{clock(points[hover].t)}</b>
              <span>
                <i />
                {label}
                <em>{format(points[hover].v)}</em>
              </span>
            </div>
          )}
        </>
      )}
    </div>
  );
}

/** 图表卡片：标题、说明、当前值 + 图 */
export function ChartCard({ title, sub, value, unit, className = "c4", children }: { title: ReactNode; sub?: ReactNode; value?: ReactNode; unit?: ReactNode; className?: string; children: ReactNode }) {
  return (
    <section className={`card cc ${className}`}>
      <div className="cc-hd">
        <div>
          <b>{title}</b>
          <span>{sub}</span>
        </div>
        {value !== undefined && (
          <strong>
            {value}
            {unit && <small>{unit}</small>}
          </strong>
        )}
      </div>
      {children}
    </section>
  );
}
