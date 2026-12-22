/**
 * 依赖图的排版（纯函数）：入口、网关与前端、业务、数据从左到右；业务层按后端给的 depth（调用深度）再分成几列，
 * 每列里按后端给的顺序从上往下排，放得下时整列上下居中；线从左边方块的右侧连到右边方块的左侧。列头只写四层的名字（业务写在它的第一列上）；
 * 没有数据层的方块时不留数据那一列、也不写它的列头。
 * 图按容器的实际大小排：一个单位就是一个像素，字不缩小；宽度用满，高度在行距的上下限之间用满。
 */
export const MAP_TIERS = ["entry", "edge", "app", "data"] as const;
export type MapTier = (typeof MAP_TIERS)[number];

export const MAP_NODE = { height: 46, minWidth: 150, maxWidth: 260 };
/** 方块里的字：从左边 left 起，右边留 right */
export const MAP_TEXT = { left: 28, right: 10 };
const SIDE = 4;
const TOP = 36;
/** 两列之间至少留这么宽给线 */
const COL_GAP = 60;
const ROW_STEP = { min: 58, max: 88 };

export interface MapLayout {
  pos: Record<string, { x: number; y: number }>;
  nodeWidth: number;
  width: number;
  height: number;
  /** 每层列头的位置（业务层在它的第一列） */
  cols: { tier: MapTier; x: number }[];
}

export function mapLayout(nodes: { id: string; tier: string; depth?: number }[], room: { width: number; height: number }): MapLayout {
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
  const columns: string[][] = [];
  for (const n of nodes) {
    const col = colIndex(n);
    if (col >= 0) (columns[col] ??= []).push(n.id);
  }
  const hasData = nodes.some((n) => n.tier === "data");
  const lastCol = hasData ? 2 + appCols : 1 + appCols;
  const inner = room.width - 2 * SIDE;
  const nodeWidth = Math.min(MAP_NODE.maxWidth, Math.max(MAP_NODE.minWidth, Math.floor((inner - lastCol * COL_GAP) / (lastCol + 1))));
  const colStep = Math.max(nodeWidth + COL_GAP, (inner - nodeWidth) / lastCol);
  const rows = Math.max(1, ...Array.from({ length: lastCol + 1 }, (_, c) => columns[c]?.length ?? 0));
  const rowStep = Math.min(ROW_STEP.max, Math.max(ROW_STEP.min, (room.height - TOP) / rows));
  const x = (col: number) => SIDE + col * colStep;
  const width = x(lastCol) + nodeWidth + SIDE;
  // 放不下、要左右滚时从上往下排：一屏只看得到两列，居中会让前几列上面空一大截
  const lead = (count: number) => (width > room.width ? 0 : (rows - count) / 2);
  const pos: MapLayout["pos"] = {};
  columns.forEach((ids, col) => ids?.forEach((id, i) => (pos[id] = { x: x(col), y: TOP + (lead(ids.length) + i) * rowStep })));
  const cols: MapLayout["cols"] = [
    { tier: "entry", x: x(0) },
    { tier: "edge", x: x(1) },
    { tier: "app", x: x(2) },
  ];
  if (hasData) cols.push({ tier: "data", x: x(lastCol) });
  return { pos, nodeWidth, width, height: TOP + rows * rowStep, cols };
}

/** 两个方块之间的曲线；有一端不在图上时返回 null */
export function mapEdgePath(layout: MapLayout, source: string, target: string): string | null {
  const p = layout.pos[source];
  const q = layout.pos[target];
  if (!p || !q) return null;
  const x1 = p.x + layout.nodeWidth;
  const y1 = p.y + MAP_NODE.height / 2;
  const x2 = q.x;
  const y2 = q.y + MAP_NODE.height / 2;
  return `M${x1},${y1}C${x1 + 50},${y1} ${x2 - 50},${y2} ${x2},${y2}`;
}

/** 宽 width 里写得下的那一段：字体是等宽的，拉丁字符 0.6 个字号宽、汉字与假名一个字号宽；超出时截短加省略号（全文由调用方放进悬停提示） */
export function fitMapText(text: string, fontSize: number, width: number): string {
  const widthOf = (c: string) => (c.charCodeAt(0) < 0x2e80 ? 0.6 : 1) * fontSize;
  const chars = [...text];
  if (chars.reduce((n, c) => n + widthOf(c), 0) <= width) return text;
  let used = widthOf("…");
  let kept = "";
  for (const c of chars) {
    used += widthOf(c);
    if (used > width) break;
    kept += c;
  }
  return `${kept.trimEnd()}…`;
}

/** 只有名字的方块（入口的域名）放不下时折成两行，折在「.」「-」后面；第二行还放不下的截短 */
export function wrapMapText(text: string, fontSize: number, width: number): string[] {
  if (fitMapText(text, fontSize, width) === text) return [text];
  const fits = [...text.matchAll(/[.-]/g)].map((m) => m.index + 1).filter((at) => fitMapText(text.slice(0, at), fontSize, width) === text.slice(0, at));
  const at = fits.at(-1);
  return at === undefined ? [fitMapText(text, fontSize, width)] : [text.slice(0, at), fitMapText(text.slice(at), fontSize, width)];
}
