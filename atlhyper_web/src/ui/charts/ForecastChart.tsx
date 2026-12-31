"use client";

/**
 * 容量预测图：每天的最大用量（实线）+ 照现在的涨法往后推（虚线）+ 80% 可能的范围（阴影）+ 满线（fullLine，默认 100%）与告警线 + 今天。
 * 给了 earlier 时左边接一段更早的：画淡一点、没有面积，与预测用的那一段隔一条线。
 * 悬停显示那一天的值（往后推的还显示范围）。文字由调用方给（本组件不碰文案）。
 */
import { useState, type ReactNode } from "react";
import { forecastGeometry, nearestForecastPoint, tickText, type ForecastDay, type ForecastProjectionDay } from "./forecast";
import { useMeasuredWidth } from "./useMeasuredWidth";

const HEIGHT = 230;

export interface ForecastChartText {
  full: string;
  alert: string; // 已带上数字
  today: string;
  actual: string;
  earlier: string;
  /** 分界线上的字 */
  usedFrom: string;
  projected: string;
  range: (low: number, high: number) => string;
  filled: string;
  fullAt: string | null; // 满的那一天的标注（已带上日期）；不会满为 null
  label: string;
}

/** 窄屏放不下五个日期，只写头、中、尾 */
const NARROW = 480;
const pct = (v: number) => `${Math.round(v)}%`;

export function ForecastChart({ history, projection, alertLine, fullLine = 100, earlier = [], text, empty }: { history: ForecastDay[]; earlier?: ForecastDay[]; projection: ForecastProjectionDay[]; alertLine: number | null; fullLine?: number; text: ForecastChartText; empty: ReactNode }) {
  const [box, width] = useMeasuredWidth();
  const [hover, setHover] = useState<number | null>(null);
  const g = forecastGeometry(history, projection, alertLine, width, HEIGHT, fullLine, earlier);
  const h = hover !== null && g ? g.points[hover] : null;
  // 分界线上的字写在宽的那一边
  const roomier = g !== null && g.usedFrom !== null && g.plot.right - g.usedFrom >= g.usedFrom - g.plot.left;
  const today = history[history.length - 1]?.day ?? "";
  const xTicks = g && width < NARROW ? g.xTicks.filter((_, i) => i % 2 === 0) : (g?.xTicks ?? []);
  const tagW = text.fullAt ? text.fullAt.length * 7 + 18 : 0;

  return (
    <div className={`chart${h ? " hov" : ""}`} ref={box} style={{ height: HEIGHT }} role="img" aria-label={text.label}>
      {!g ? (
        width > 0 && <div className="empty">{empty}</div>
      ) : (
        <>
          <svg width={width} height={HEIGHT} onMouseMove={(e) => setHover(nearestForecastPoint(g.points, e.nativeEvent.offsetX))} onMouseLeave={() => setHover(null)}>
            {g.yTicks.map((t, i) => (
              <g key={i}>
                <line className={`gl${i === 0 ? " z" : ""}`} x1={g.plot.left} x2={g.plot.right} y1={t.y} y2={t.y} />
                <text className="yl" x={g.plot.left - 8} y={t.y + 3.5} textAnchor="end">{pct(t.v)}</text>
              </g>
            ))}
            <line className="th" x1={g.plot.left} x2={g.plot.right} y1={g.fullY} y2={g.fullY} />
            <text className="thl" x={g.plot.left + 6} y={g.fullLabelY}>{text.full}</text>
            {g.alertY !== null && g.alertLabelY !== null && (
              <>
                <line className="th" x1={g.plot.left} x2={g.plot.right} y1={g.alertY} y2={g.alertY} />
                <text className="thl" x={g.plot.left + 6} y={g.alertLabelY}>{text.alert}</text>
              </>
            )}
            {g.cone && <path className="fc-cone" d={g.cone} />}
            {g.usedFrom !== null && (
              <>
                <path className="ln fc-old" d={g.earlierLine} />
                <line className="fc-now" x1={g.usedFrom} x2={g.usedFrom} y1={g.plot.top} y2={g.plot.bottom} />
                {width >= NARROW && (
                  <text className="thl" x={roomier ? g.usedFrom + 5 : g.usedFrom - 5} y={g.plot.bottom - 6} textAnchor={roomier ? "start" : "end"}>{text.usedFrom}</text>
                )}
              </>
            )}
            <path className="fc-area" d={g.histArea} />
            <path className="ln" d={g.histLine} />
            {g.projLine && <path className="fc-proj" d={g.projLine} />}
            <line className="fc-now" x1={g.now.x} x2={g.now.x} y1={g.plot.top - 6} y2={g.plot.bottom} />
            <text className="thl" x={g.now.x} y={g.plot.top - 9} textAnchor="middle">{text.today}</text>
            <circle className="ed" cx={g.now.x} cy={g.now.y} r={4.5} />
            {g.fullX !== null && text.fullAt && (
              <g>
                <circle className="pd" cx={g.fullX} cy={g.fullY} r={5} />
                <rect className="ac" x={g.fullX + 12 + tagW <= g.plot.right ? g.fullX + 12 : g.fullX - 12 - tagW} y={g.fullY - 10.5} width={tagW} height={21} rx={6} />
                <text className="at" x={(g.fullX + 12 + tagW <= g.plot.right ? g.fullX + 12 : g.fullX - 12 - tagW) + tagW / 2} y={g.fullY + 4} textAnchor="middle">{text.fullAt}</text>
              </g>
            )}
            {xTicks.map((t, i) => (
              <text key={i} className="xl" x={t.x} y={HEIGHT - 5} textAnchor={i === 0 ? "start" : i === xTicks.length - 1 ? "end" : "middle"}>{tickText(t.day, today)}</text>
            ))}
            {h && (
              <>
                <line className="ch" x1={h.x} x2={h.x} y1={g.plot.top} y2={g.plot.bottom} />
                <circle className="hd" cx={h.x} cy={h.y} r={4} />
              </>
            )}
            <rect className="hit" x={g.plot.left} y={g.plot.top} width={g.plot.right - g.plot.left} height={g.plot.bottom - g.plot.top} />
          </svg>
          {h && (
            <div className="tt" style={{ left: Math.min(h.x + 14, width - 170), top: 0 }}>
              <b>{h.day}</b>
              <span>
                {h.earlier ? text.earlier : h.past ? text.actual : text.projected}
                <em>{h.value >= fullLine ? text.filled : pct(h.value)}</em>
              </span>
              {!h.past && h.value < fullLine && h.low !== undefined && h.high !== undefined && <span>{text.range(h.low, h.high)}</span>}
            </div>
          )}
        </>
      )}
    </div>
  );
}
