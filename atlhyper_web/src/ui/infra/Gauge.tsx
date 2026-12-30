"use client";

/** 一个仪表：弧形的里面带一小条曲线（CPU、内存），其余是圆环。画到几成由后端给，说不出的只画底圈 */
import type { ReactNode } from "react";
import type { TimePoint } from "@/ui/charts/timechart";
import type { Tone } from "@/ui/primitives/basic";
import { Tile } from "./Tile";
import type { Figure } from "./units";

export interface GaugeView {
  metric: string;
  title: string;
  size: string;
  figure: Figure;
  /** 0–100；null = 说不出占几成 */
  fill: number | null;
  tone: Tone;
  tag: ReactNode;
  lines: string[];
  /** 弧形里面那条小曲线，纵轴 0–100 */
  spark?: TimePoint[];
}

const R = 60;
/** 弧从左下转到右下，留出下面一截 */
const [FROM, SWEEP] = [149, 242];

const at = (deg: number) => {
  const a = (deg * Math.PI) / 180;
  return `${(80 + R * Math.cos(a)).toFixed(2)},${(72 + R * Math.sin(a)).toFixed(2)}`;
};

/** 画到几成的那一段弧；整圈的拆成两半 */
export function arcPath(pct: number, ring: boolean): string {
  const [from, sweep] = ring ? [-90, 359.9] : [FROM, SWEEP];
  const turn = (sweep * Math.min(Math.max(pct, 0), 100)) / 100;
  return `M${at(from)}A${R},${R} 0 ${turn > 180 ? 1 : 0} 1 ${at(from + turn)}`;
}

function sparkPath(points: TimePoint[]): string {
  const [t0, t1] = [points[0].t, points[points.length - 1].t];
  return points.map((p) => `${(42 + ((p.t - t0) / (t1 - t0 || 1)) * 76).toFixed(1)},${(126 - (Math.min(Math.max(p.v, 0), 100) / 100) * 26).toFixed(1)}`).join("L");
}

export function Gauge({ g, className }: { g: GaugeView; className?: string }) {
  const ring = g.spark === undefined;
  const line = g.spark && g.spark.length > 1 ? sparkPath(g.spark) : "";
  return (
    <Tile className={`gauge m-${g.metric}${g.tone ? ` ${g.tone}` : ""}${className ? ` ${className}` : ""}`} title={<>{g.title}{g.tag}</>} aside={g.size && <span>{g.size}</span>}>
      <div className="ga">
        <svg viewBox="0 0 160 138" aria-hidden="true">
          <path className="ga-trk" d={arcPath(100, ring)} />
          {g.fill !== null && g.fill > 0 && <path className="ga-arc" d={arcPath(g.fill, ring)} />}
          {line && <path className="ga-sp" d={`M42,126L${line}L118,126Z`} />}
          {line && <path className="ga-sl" d={`M${line}`} />}
        </svg>
        <strong className={ring ? "ga-rg" : undefined}>{g.figure.num}<small>{g.figure.unit}</small></strong>
      </div>
      <p>{g.lines.map((l) => <span key={l}>{l}</span>)}</p>
    </Tile>
  );
}
