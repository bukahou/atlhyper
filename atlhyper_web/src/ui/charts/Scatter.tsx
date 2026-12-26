"use client";

/**
 * 散点图（链路页：每个点是一条请求）。放在 .cc-fill 的卡片里时填满卡片剩下的高度，旁边的卡片更高也不留空白。出错的点用红色；点可以点击；悬停显示时间与数。
 */
import { useState } from "react";
import { clockText, crossesDays, rowTime } from "@/ui/format/time";
import { scatterGeometry } from "./scatter";
import { useMeasuredBox } from "./useMeasuredWidth";

/** 最矮这么高 */
const MIN_HEIGHT = 230;
const PAD = { left: 56, bottom: 18, top: 6 };

export interface ScatterPoint {
  key: string;
  t: number;
  v: number;
  bad?: boolean;
}

export function Scatter({ points, label, empty, format, onPick }: { points: ScatterPoint[]; label: string; empty: React.ReactNode; format: (v: number) => string; onPick?: (key: string) => void }) {
  const [hover, setHover] = useState<number | null>(null);
  const [box, width, measured] = useMeasuredBox();
  const H = Math.max(MIN_HEIGHT, measured);
  const plotW = Math.max(0, width - PAD.left - 8);
  const plotH = H - PAD.bottom - PAD.top;
  const g = scatterGeometry(points, plotW, plotH);
  if (!g) return <div className="empty">{empty}</div>;
  // 跨天的范围刻度与提示带日期
  const withDate = g ? crossesDays(g.t0, g.t1) : false;
  const time = (t: number) => clockText(t, withDate);
  const hp = hover === null ? null : points[hover];
  return (
    <div className="chart scatter" ref={box} onMouseLeave={() => setHover(null)}>
      <svg width={width} height={H} className="scatter-svg" role="img" aria-label={label}>
        {[0, 0.5, 1].map((f) => (
          <g key={f}>
            <line x1={PAD.left} x2={width - 8} y1={PAD.top + plotH * (1 - f)} y2={PAD.top + plotH * (1 - f)} style={{ stroke: "var(--line)" }} />
            <text x={PAD.left - 6} y={PAD.top + plotH * (1 - f) + 4} textAnchor="end" style={{ fontSize: 11, fill: "var(--fg3)" }}>
              {format(g.max * f)}
            </text>
          </g>
        ))}
        <text x={PAD.left} y={H - 4} style={{ fontSize: 11, fill: "var(--fg3)" }}>{time(g.t0)}</text>
        <text x={width - 8} y={H - 4} textAnchor="end" style={{ fontSize: 11, fill: "var(--fg3)" }}>{time(g.t1)}</text>
        {g.xy.map((p, i) => (
          <circle data-mouse-twin=""
            key={points[i].key}
            cx={PAD.left + p.x}
            cy={PAD.top + p.y}
            r={hover === i ? 5 : 3.5}
            style={{ fill: points[i].bad ? "var(--crit)" : "var(--series)", opacity: 0.85, cursor: onPick ? "pointer" : "default" }}
            onMouseEnter={() => setHover(i)}
            onClick={() => onPick?.(points[i].key)}
          />
        ))}
      </svg>
      {hp && hover !== null && (
        <div className="tt" style={{ top: 4, left: `${Math.min(78, (g.xy[hover].x / plotW) * 100)}%` }}>
          <b>{rowTime(new Date(hp.t).toISOString(), withDate)}</b>
          <span>
            <em>{format(hp.v)}</em>
          </span>
        </div>
      )}
    </div>
  );
}
