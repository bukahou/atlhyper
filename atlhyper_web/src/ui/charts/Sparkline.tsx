"use client";

/**
 * 表格里的迷你曲线：末点加圆点，可带填充。颜色跟着状态（warn / crit 时换成状态色），平时用曲线色。
 */
import { useId } from "react";
import type { Tone } from "@/ui/primitives/basic";
import { sparkGeometry } from "./sparkline";

const TONE_COLOR: Record<string, string> = { warn: "var(--warn-fill)", crit: "var(--crit)", ok: "var(--ok)" };

export function Sparkline({ values, tone = "", fill = true }: { values: number[]; tone?: Tone; fill?: boolean }) {
  const gid = useId();
  const g = sparkGeometry(values);
  if (!g) return <svg className="spark" viewBox="0 0 120 28" aria-hidden="true" />;
  const color = TONE_COLOR[tone] ?? "var(--series)";
  return (
    <svg className="spark" viewBox="0 0 120 28" preserveAspectRatio="none" aria-hidden="true">
      <defs>
        <linearGradient id={gid} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0" style={{ stopColor: color, stopOpacity: 0.3 }} />
          <stop offset="1" style={{ stopColor: color, stopOpacity: 0 }} />
        </linearGradient>
      </defs>
      {fill && <path d={g.area} fill={`url(#${gid})`} />}
      <path d={g.line} fill="none" style={{ stroke: color }} strokeWidth={1.6} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

/** 迷你曲线 + 右边的当前值（表格的一格） */
export function SparkValue({ values, tone = "", children }: { values: number[]; tone?: Tone; children: React.ReactNode }) {
  return (
    <span className="sp">
      <Sparkline values={values} tone={tone} />
      <em className={tone === "warn" || tone === "crit" ? "hot" : ""}>{children}</em>
    </span>
  );
}
