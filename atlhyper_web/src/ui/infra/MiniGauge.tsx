/** 表里的小圆弧：几成与数；系统盘不是 / 的旁边写挂在哪里 */
import type { NodeGauge } from "./gauge-text";
import { arcPath } from "./Gauge";

export function MiniGauge({ g }: { g: NodeGauge }) {
  return (
    <span className={`fl-g${g.tone === "warn" || g.tone === "crit" ? ` ${g.tone}` : ""}`}>
      <svg viewBox="12 4 136 108" aria-hidden="true">
        <path className="ga-trk" d={arcPath(100, false)} />
        {g.fill !== null && g.fill > 0 && <path className="ga-arc" d={arcPath(g.fill, false)} />}
      </svg>
      <em>{Math.round(g.value)}%</em>
      {g.mount !== "" && g.mount !== "/" && <small>{g.mount}</small>}
    </span>
  );
}
