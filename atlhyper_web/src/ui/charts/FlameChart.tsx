"use client";

/**
 * 火焰图：从上往下是谁调用谁，越宽占得越多；底色分自己的代码 / 库和运行时 / 停住的地方。悬停显示值与占比。
 * 树已由后端裁好（占比太小的合成「其它」），这里只画。
 */
import { useState } from "react";
import { clipLabel, flameRows, type FlameNode } from "./flame";

const W = 1000;
const ROW_H = 26;

/** 底色对应的样式类（与 pages.css 的 .fr / .ft 一致） */
const CLASS_STYLE: Record<FlameNode["class"], string> = { own: "own", lib: "lib", blocked: "hot", other: "lib", root: "lib" };

export function FlameChart({ tree, label, format, otherLabel, shareLabel }: { tree: FlameNode; label: string; format: (v: number) => string; otherLabel: string; shareLabel: string }) {
  const [hover, setHover] = useState<number | null>(null);
  const { rows, depth } = flameRows(tree, W);
  if (rows.length === 0) return null;
  const H = depth * ROW_H;
  const name = (n: FlameNode) => (n.class === "other" ? otherLabel : n.name);
  const hr = hover === null ? null : rows[hover];
  return (
    <div className="flamewrap">
      <div className="flame chart" style={{ position: "relative" }} onMouseLeave={() => setHover(null)}>
        <svg viewBox={`0 0 ${W} ${H}`} width="100%" role="img" aria-label={label} style={{ display: "block" }}>
          {rows.map((r, i) => {
            const cls = CLASS_STYLE[r.node.class];
            const text = r.w > 40 ? clipLabel(name(r.node), r.w - 14) : "";
            return (
              <g key={i} onMouseEnter={() => setHover(i)}>
                <rect className={`fr ${cls}`} x={r.x} y={r.depth * ROW_H} width={Math.max(2, r.w)} height={ROW_H - 1} rx={3} />
                {text && (
                  <text className={`ft ${cls}`} x={r.x + 7} y={r.depth * ROW_H + 16.5}>
                    {text}
                  </text>
                )}
              </g>
            );
          })}
        </svg>
        {hr && (
          <div className="tt" style={{ left: `${Math.min((hr.x / W) * 100, 70)}%`, top: (hr.depth + 1) * ROW_H + 4 }}>
            <b>{name(hr.node)}</b>
            <span>
              {format(hr.node.value)}
              <em>{`${((hr.node.value / tree.value) * 100).toFixed(1)}% ${shareLabel}`}</em>
            </span>
          </div>
        )}
      </div>
    </div>
  );
}
