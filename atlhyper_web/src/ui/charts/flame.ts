/**
 * 火焰图（剖析）的布局：根在最上面，子节点按后端给的顺序从左往右排，宽度按值占根的比例。纯函数。
 */
import type { components } from "@/types/api.gen";

export type FlameNode = components["schemas"]["ProfileNode"];

export interface FlameRow {
  node: FlameNode;
  x: number;
  w: number;
  depth: number;
}

/** 每个节点一行矩形；值为 0 的根返回空 */
export function flameRows(root: FlameNode, width: number): { rows: FlameRow[]; depth: number } {
  const rows: FlameRow[] = [];
  if (root.value <= 0) return { rows, depth: 0 };
  const scale = width / root.value;
  let depth = 0;
  const walk = (n: FlameNode, x: number, d: number) => {
    depth = Math.max(depth, d);
    rows.push({ node: n, x, w: n.value * scale, depth: d });
    let cx = x;
    for (const c of n.children) {
      walk(c, cx, d + 1);
      cx += c.value * scale;
    }
  };
  walk(root, 0, 0);
  return { rows, depth: depth + 1 };
}

/** 按宽度截断名字（等宽字体按字数估）；放不下两个字时不写 */
export function clipLabel(text: string, px: number, charW = 6.6): string {
  const max = Math.floor(px / charW);
  if (max < 3) return "";
  return text.length <= max ? text : `${text.slice(0, max - 1)}…`;
}
