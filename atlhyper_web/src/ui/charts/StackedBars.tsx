"use client";

/**
 * 堆叠柱图（日志每分钟的条数这类）：底部是时间，悬停一根柱显示那一刻各层的数。
 * 层的颜色由调用方给（CSS 变量），数的写法也由调用方给。给了 onPick 时柱子可点，picked 那一根突出显示。
 * missing 为真的几格没有数（不是 0）：压一层灰，不能点，左右键跳过。
 */
import { useState } from "react";
import { clockText, seriesCrossesDays } from "@/lib/format/time";
import { barsGeometry, nextBar } from "./bars";
import { useMeasuredWidth } from "./useMeasuredWidth";

export interface BarLayer {
  key: string;
  label: string;
  color: string;
}

export function StackedBars({ points, layers, times, label, empty, format, tickLabel, height = 120, picked, onPick, missing }: { points: Record<string, number>[]; layers: BarLayer[]; times: string[]; label: string; empty: React.ReactNode; format: (v: number) => string; /** 底部刻度的写法；不给时按时刻（时:分，跨天时带月-日） */ tickLabel?: (time: string) => string; /** 柱区的高（默认 120） */ height?: number; picked?: number | null; onPick?: (i: number) => void; missing?: { at: boolean[]; text: string } }) {
  const [hover, setHover] = useState<number | null>(null);
  const [box, width] = useMeasuredWidth();
  const H = height;
  const lit = hover ?? picked ?? null;
  const g = barsGeometry(
    points,
    layers.map((l) => l.key),
    width,
    H,
  );
  if (!g) return <div className="empty">{empty}</div>;
  const color = new Map(layers.map((l) => [l.key, l.color]));
  // 跨天的范围（如 7 天）刻度带日期
  const withDate = seriesCrossesDays(times.map((x) => Date.parse(x)));
  const tick = (i: number) => (!times[i] ? "" : tickLabel ? tickLabel(times[i]) : clockText(Date.parse(times[i]), withDate));
  // 底部的时刻：窄得放不下三个时只写头尾
  const ticks = (width < (withDate ? 260 : 160) ? [0, points.length - 1] : [0, Math.floor(points.length / 2), points.length - 1]).filter((v, i, a) => a.indexOf(v) === i);
  const h = hover === null ? null : points[hover];
  // 能点选的柱图用键盘：停在图上，左右键换一格
  const onKeyDown = (e: React.KeyboardEvent) => {
    const step = { ArrowLeft: -1, ArrowRight: 1 }[e.key];
    if (!onPick || !step) return;
    e.preventDefault();
    const next = nextBar(points.length, picked ?? null, step, missing?.at);
    if (next !== null) onPick(next);
  };
  return (
    <div className="chart" ref={box} style={{ position: "relative", height: H + 18 }} onMouseLeave={() => setHover(null)}>
      <svg width={width} height={H + 18} role="img" aria-label={label} tabIndex={onPick ? 0 : undefined} onKeyDown={onPick && onKeyDown}>
        {g.bars.map((b, i) => (
          <g key={i} onMouseEnter={() => setHover(i)} onClick={onPick && !missing?.at[i] ? () => onPick(i) : undefined} style={onPick && !missing?.at[i] ? { cursor: "pointer" } : undefined}>
            <rect x={b.x - 1} y={0} width={b.w + 2} height={H} fill={picked === i ? "var(--fg4)" : "transparent"} opacity={picked === i ? 0.18 : 1} />
            {missing?.at[i] && <rect className="hs-blank" x={(i * width) / points.length} y={0} width={width / points.length} height={H} />}
            {b.segs.map((s) => (
              <rect key={s.key} x={b.x} y={s.y} width={b.w} height={Math.max(0.5, s.h)} rx={1.5} style={{ fill: color.get(s.key), opacity: lit === null || lit === i ? 1 : 0.55 }} />
            ))}
          </g>
        ))}
        {ticks.map((i) => (
          <text key={i} x={i === 0 ? 0 : i === points.length - 1 ? width : g.bars[i].x + g.bars[i].w / 2} y={H + 14} textAnchor={i === 0 ? "start" : i === points.length - 1 ? "end" : "middle"} className="tick" style={{ fontSize: 11, fill: "var(--fg3)" }}>
            {tick(i)}
          </text>
        ))}
      </svg>
      {h && hover !== null && (
        <div className="tt" style={{ position: "absolute", top: 4, left: `${Math.min(80, (hover / points.length) * 100)}%` }}>
          <b>{tick(hover)}</b>
          {missing?.at[hover] ? <span>{missing.text}</span> : layers.map((l) => (
            <span key={l.key}>
              {l.label}
              <em>{format(h[l.key] ?? 0)}</em>
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
