/** 图上的一条竖标记：顶上一个小三角，停上去说是什么；给了点了做什么的，鼠标点得到、键盘也到得了 */
import type { DrawnMark } from "./marks";

export function MarkLine({ mark: m, top, bottom }: { mark: DrawnMark; top: number; bottom: number }) {
  return (
    <g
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
      <line x1={m.x} x2={m.x} y1={top} y2={bottom} />
      <path d={`M${m.x - 5},${top - 2}L${m.x + 5},${top - 2}L${m.x},${top + 5}Z`} />
      {m.count > 1 && <text className="rel-n" x={m.x + 7} y={top + 5}>{m.text}</text>}
      <rect className="rh" x={m.x - 6} y={top - 4} width={12} height={bottom - top + 4} />
    </g>
  );
}
