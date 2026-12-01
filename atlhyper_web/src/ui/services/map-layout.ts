/**
 * 依赖图的排版（纯函数）：四层从左到右各一列，每层里按后端给的顺序从上往下排；线从左边方块的右侧连到右边方块的左侧。
 */
export const MAP_TIERS = ["entry", "edge", "app", "data"] as const;
export type MapTier = (typeof MAP_TIERS)[number];

export const MAP_NODE = { width: 200, height: 46 };
const COL_X = [20, 300, 580, 860];
const TOP = 54;
const GAP = 66;

export interface MapLayout {
  pos: Record<string, { x: number; y: number }>;
  width: number;
  height: number;
  /** 每列的标题位置 */
  cols: { tier: MapTier; x: number }[];
}

export function mapLayout(nodes: { id: string; tier: string }[]): MapLayout {
  const pos: MapLayout["pos"] = {};
  const count: Record<string, number> = {};
  let rows = 0;
  for (const n of nodes) {
    const col = MAP_TIERS.indexOf(n.tier as MapTier);
    if (col < 0) continue;
    const i = count[n.tier] ?? 0;
    count[n.tier] = i + 1;
    rows = Math.max(rows, i + 1);
    pos[n.id] = { x: COL_X[col], y: TOP + i * GAP };
  }
  return {
    pos,
    width: COL_X[3] + MAP_NODE.width + 20,
    height: TOP + Math.max(1, rows) * GAP,
    cols: MAP_TIERS.map((tier, i) => ({ tier, x: COL_X[i] })),
  };
}

/** 两个方块之间的曲线；有一端不在图上时返回 null */
export function mapEdgePath(layout: MapLayout, source: string, target: string): string | null {
  const p = layout.pos[source];
  const q = layout.pos[target];
  if (!p || !q) return null;
  const x1 = p.x + MAP_NODE.width;
  const y1 = p.y + MAP_NODE.height / 2;
  const x2 = q.x;
  const y2 = q.y + MAP_NODE.height / 2;
  return `M${x1},${y1}C${x1 + 50},${y1} ${x2 - 50},${y2} ${x2},${y2}`;
}
