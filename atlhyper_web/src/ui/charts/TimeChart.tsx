"use client";

/**
 * 时间折线图（一条线 + 面积）：量出容器宽度后按像素画，文字不变形；悬停显示竖线、圆点和时间与数值。
 */
import { useId, useState, type ReactNode } from "react";
import { clockText, seriesCrossesDays } from "@/ui/format/time";
import type { FreshnessSignal } from "@/types/observe";
import { NoTelemetry, useNoTelemetry } from "@/ui/states/NoTelemetry";
import { StaleMark } from "@/ui/states/Stale";
import { nearestIndex, timeChartGeometry, type AxisScale, type TimeSpan, type TimeChartGeometry, type TimePoint, type UsualBand } from "./timechart";
import { mergeMarks, type DrawnMark, type MergedMarkText, type TimeMark } from "./marks";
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
 * extra：附加的细线（如 P50 / P99），与主线同一纵轴、同一时间点；悬停时一起显示
 * span：所看的那一段时间，横轴照它画；主控刚启动只有几秒数据时，四个刻度才不会是同一个时刻
 * band：平时的范围（后端按基线算好的上下沿），画成一条横带，标签写在带的右端上方
 */

export function TimeChart({ points, yMax, format, label, empty, refLine, extra = [], band, marks = [], mergedMark, scale, span, callout }: { points: TimePoint[]; yMax?: number; format: (v: number) => string; label: string; empty: ReactNode; refLine?: { value: number; label: string }; extra?: { label: string; points: TimePoint[] }[]; band?: UsualBand & { label: string }; marks?: TimeMark[]; mergedMark?: MergedMarkText; scale?: AxisScale; span?: TimeSpan; callout?: { t: number; v: number; text: string } }) {
  const [box, width] = useMeasuredWidth();
  const [hover, setHover] = useState<number | null>(null);
  const gid = useId();
  const g = timeChartGeometry(points, width, HEIGHT, yMax, refLine?.value, extra.map((e) => e.points), band, scale, span);
  // 跨天的范围（如 7 天）刻度与提示带日期
  const withDate = seriesCrossesDays([...(span ? [span.from, span.to] : []), ...points.map((p) => p.t)].sort((a, b) => a - b));
  const clock = (t: number) => clockText(t, withDate);
  // 带日期的刻度长：图窄时四个写不下，改三个
  const xTicks = !g ? [] : withDate && g.plot.right - g.plot.left < DATED_TICKS_WIDTH ? threeTicks(g) : g.xTicks;

  // 给了 mergedMark 的图：挤在一起的竖标记合成一条
  const drawnMarks: DrawnMark[] = !g ? [] : mergedMark ? mergeMarks(marks, g.xAt, mergedMark, g.plot.right) : marks.flatMap((m) => {
    const x = g.xAt(m.t);
    return x === null ? [] : [{ ...m, x, count: 1 }];
  });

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
            {band && g.band && (
              <rect className="bd" x={g.plot.left} y={g.band.top} width={g.plot.right - g.plot.left} height={Math.max(g.band.bottom - g.band.top, 1)} />
            )}
            {refLine && g.refY !== null && (
              <line className="th" x1={g.plot.left} x2={g.plot.right} y1={g.refY} y2={g.refY} />
            )}
            <path d={g.area} fill={`url(#${gid})`} />
            {g.extraLines.map((d, i) => d && <path key={i} className={`ln s${i + 2} dim`} d={d} />)}
            <path className="ln" d={g.line} />
            {hover !== null && (
              <>
                <line className="ch" x1={g.coords[hover].x} x2={g.coords[hover].x} y1={g.plot.top} y2={g.plot.bottom} />
                <circle className="hd" cx={g.coords[hover].x} cy={g.coords[hover].y} r={4} />
              </>
            )}
            <rect className="hit" x={g.plot.left} y={g.plot.top} width={g.plot.right - g.plot.left} height={g.plot.bottom - g.plot.top} />
            {/* 竖标记画在悬停层上面：点得到 */}
            {drawnMarks.map((m, i) => {
              const mx = m.x;
              return (
                <g
                  key={i}
                  className={`rel${m.on ? " on" : ""}`}
                  role={m.onSelect ? "button" : undefined}
                  tabIndex={m.onSelect ? 0 : undefined}
                  aria-label={m.label}
                  onClick={m.onSelect}
                  onKeyDown={(e) => {
                    if (m.onSelect && (e.key === "Enter" || e.key === " ")) {
                      e.preventDefault();
                      m.onSelect();
                    }
                  }}
                >
                  <title>{m.label}</title>
                  <line x1={mx} x2={mx} y1={g.plot.top} y2={g.plot.bottom} />
                  <path d={`M${mx - 5},${g.plot.top - 2}L${mx + 5},${g.plot.top - 2}L${mx},${g.plot.top + 5}Z`} />
                  {m.count > 1 && <text className="rel-n" x={mx + 7} y={g.plot.top + 5}>{m.text}</text>}
                  <rect className="rh" x={mx - 6} y={g.plot.top - 4} width={12} height={g.plot.bottom - g.plot.top + 4} />
                </g>
              );
            })}
            {/* 线旁边的字：靠哪边写得下就写哪边 */}
            {[...drawnMarks.flatMap((m) => (m.text && m.count === 1 ? [{ x: m.x as number | null, y: g.plot.top + 10, text: m.text, cls: " rel-t" }] : [])),
              ...(callout ? [{ x: g.xAt(callout.t), y: g.plot.top + 26, text: callout.text, cls: "" }] : [])].map((n) => n.x !== null && (
              <text key={n.text} className={`thl over${n.cls}`} x={n.x + (n.x > width / 2 ? -10 : 10)} y={n.y} textAnchor={n.x > width / 2 ? "end" : "start"}>{n.text}</text>
            ))}
            {/* 两条线的说明画在最上面、带底色描边：不被曲线和竖标记穿过 */}
            {[
              [band?.label, g.labels.bandLabelY],
              [refLine?.label, g.labels.refLabelY],
            ].map(([text, y]) => text && y !== null && (
              <text key={text} className="thl over" x={g.plot.right - 4} y={y} textAnchor="end">{text}</text>
            ))}
          </svg>
          {hover !== null && (
            <div className="tt" style={{ left: Math.min(g.coords[hover].x + 14, width - 150), top: 0 }}>
              <b>{clock(points[hover].t)}</b>
              <span>
                <i />
                {label}
                <em>{format(points[hover].v)}</em>
              </span>
              {extra.map((e, i) => {
                const p = e.points.find((q) => q.t === points[hover].t);
                return p ? (
                  <span key={e.label}>
                    <i className={`s${i + 2}`} />
                    {e.label}
                    <em>{format(p.v)}</em>
                  </span>
                ) : null;
              })}
            </div>
          )}
        </>
      )}
    </div>
  );
}

/** 图表卡片：标题、说明、当前值 + 图 */
/** signal：图的数据来自哪个信号（后端判它断了时图变淡并标「数据旧了」） */
export function ChartCard({ title, sub, value, unit, className = "c4", signal, children }: { title: ReactNode; sub?: ReactNode; value?: ReactNode; unit?: ReactNode; className?: string; signal?: FreshnessSignal; children: ReactNode }) {
  const noTelemetry = useNoTelemetry() && signal !== undefined && signal !== "k8s";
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
      {noTelemetry ? <NoTelemetry /> : <StaleMark signal={signal}>{children}</StaleMark>}
    </section>
  );
}
