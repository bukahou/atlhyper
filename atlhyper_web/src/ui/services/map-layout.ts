/**
 * 依赖图的排版（纯函数）：入口、网关与前端、业务、数据从左到右；业务层按后端给的 depth（调用深度）再分成几列，
 * 每列里按后端给的顺序从上往下排；线从左边方块的右侧连到右边方块的左侧。列头只写四层的名字（业务写在它的第一列上）；
 * 没有数据层的方块时不留数据那一列、也不写它的列头。
 */
export const MAP_TIERS = ["entry", "edge", "app", "data"] as const;
export type MapTier = (typeof MAP_TIERS)[number];

export const MAP_NODE = { width: 200, height: 46 };
/** 方块里的字：从左边 left 起，最宽 width（右边留 10） */
export const MAP_TEXT = { left: 28, width: MAP_NODE.width - 28 - 10 };
const LEFT = 20;
const COL_STEP = 280;
const TOP = 54;
const GAP = 66;

export interface MapLayout {
  pos: Record<string, { x: number; y: number }>;
  width: number;
  height: number;
  /** 每层列头的位置（业务层在它的第一列） */
  cols: { tier: MapTier; x: number }[];
}

export function mapLayout(nodes: { id: string; tier: string; depth?: number }[]): MapLayout {
  // 业务层占几列：depth 从 1 起，没给（旧接口）当 1
  const appCol = (n: { depth?: number }) => Math.max(1, n.depth ?? 1) - 1;
  const appCols = Math.max(1, ...nodes.filter((n) => n.tier === "app").map((n) => appCol(n) + 1));
  const colIndex = (n: { tier: string; depth?: number }): number => {
    switch (n.tier as MapTier) {
      case "entry":
        return 0;
      case "edge":
        return 1;
      case "app":
        return 2 + appCol(n);
      case "data":
        return 2 + appCols;
      default:
        return -1;
    }
  };
  const x = (col: number) => LEFT + col * COL_STEP;
  const pos: MapLayout["pos"] = {};
  const count: Record<number, number> = {};
  let rows = 0;
  for (const n of nodes) {
    const col = colIndex(n);
    if (col < 0) continue;
    const i = count[col] ?? 0;
    count[col] = i + 1;
    rows = Math.max(rows, i + 1);
    pos[n.id] = { x: x(col), y: TOP + i * GAP };
  }
  const hasData = nodes.some((n) => n.tier === "data");
  const lastCol = hasData ? 2 + appCols : 1 + appCols;
  const cols: MapLayout["cols"] = [
    { tier: "entry", x: x(0) },
    { tier: "edge", x: x(1) },
    { tier: "app", x: x(2) },
  ];
  if (hasData) cols.push({ tier: "data", x: x(lastCol) });
  return {
    pos,
    width: x(lastCol) + MAP_NODE.width + 20,
    height: TOP + Math.max(1, rows) * GAP,
    cols,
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

/** 方块里写得下的那一段：字体是等宽的，拉丁字符 0.6 个字号宽、汉字与假名一个字号宽；超出时截短加省略号（全文由调用方放进悬停提示） */
export function fitMapText(text: string, fontSize: number): string {
  const widthOf = (c: string) => (c.charCodeAt(0) < 0x2e80 ? 0.6 : 1) * fontSize;
  const chars = [...text];
  if (chars.reduce((n, c) => n + widthOf(c), 0) <= MAP_TEXT.width) return text;
  let used = widthOf("…");
  let kept = "";
  for (const c of chars) {
    used += widthOf(c);
    if (used > MAP_TEXT.width) break;
    kept += c;
  }
  return `${kept.trimEnd()}…`;
}
