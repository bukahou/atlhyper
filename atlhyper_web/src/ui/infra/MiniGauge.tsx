/** 表里的小圆弧：几成与数。节点的系统盘不是 / 的旁边写挂在哪里，中间件的旁边写是多少 */
import type { NodeGauge } from "./gauge-text";
import { arcPath } from "./Gauge";

/** fill 为 null = 说不出占几成，只写数 */
export function MiniArc({ fill, tone, children }: { fill: number | null; tone: string; children: React.ReactNode }) {
  return (
    <span className={`fl-g${tone === "warn" || tone === "crit" ? ` ${tone}` : ""}`}>
      {fill !== null && (
        <svg viewBox="12 4 136 108" aria-hidden="true">
          <path className="ga-trk" d={arcPath(100, false)} />
          {fill > 0 && <path className="ga-arc" d={arcPath(fill, false)} />}
        </svg>
      )}
      {children}
    </span>
  );
}

export function MiniGauge({ g }: { g: NodeGauge }) {
  return (
    <MiniArc fill={g.fill ?? 0} tone={g.tone}>
      <em>{Math.round(g.value)}%</em>
      {g.mount !== "" && g.mount !== "/" && <small>{g.mount}</small>}
    </MiniArc>
  );
}
