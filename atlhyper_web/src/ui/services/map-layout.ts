/**
 * 依赖图一个框里的排版（纯函数）：每一块在第几列、同一列里的先后都是后端给的，这里只算像素。
 * 每列上下居中；放不下（窄屏、列多）时方块不再缩小、从上往下排，框里左右滚。一列里块太多时换成矮的一种，一屏看得到更多。
 */
import type { ServiceMapView } from "@/api/observe-services";

export type MapBox = ServiceMapView["boxes"][number];
export type MapTile = MapBox["tiles"][number];

/** 方块多大、隔多远、四周留多少 */
export interface LayoutSize {
  minWidth: number;
  maxWidth: number;
  height: number;
  compactHeight: number;
  gapX: number;
  gapY: number;
  compactGapY: number;
  left: number;
  top: number;
  bottom: number;
}

export const TILE: LayoutSize = { minWidth: 138, maxWidth: 212, height: 44, compactHeight: 32, gapX: 21, gapY: 14, compactGapY: 8, left: 16, top: 48, bottom: 18 };
/** 一列里超过这么多块时用矮的：一行只写名字与请求数 */
const COMPACT_OVER = 10;

export interface BoxLayout {
  width: number;
  height: number;
  tileWidth: number;
  tileHeight: number;
  compact: boolean;
  at: Record<string, { x: number; y: number }>;
  /** 每一列：左边在哪、上下哪些高度空着能过线（隔着一列以上的线从这里走，不从别的方块底下穿过去） */
  lanes: { x: number; free: number[] }[];
}

export function boxLayout(box: { columns: number; tiles: { key: string; column: number }[] }, room: number, size: LayoutSize = TILE): BoxLayout {
  const columns = Array.from({ length: box.columns }, (_, c) => box.tiles.filter((t) => t.column === c));
  const rows = Math.max(1, ...columns.map((c) => c.length));
  const compact = rows > COMPACT_OVER;
  const tileHeight = compact ? size.compactHeight : size.height;
  const step = tileHeight + (compact ? size.compactGapY : size.gapY);
  const inner = room - 2 * size.left;
  const tileWidth = Math.min(size.maxWidth, Math.max(size.minWidth, Math.floor((inner - (box.columns - 1) * size.gapX) / box.columns)));
  const needed = box.columns * tileWidth + (box.columns - 1) * size.gapX;
  // 有富余时把列拉开，线好认；一两列的不拉到两头去
  const stepX = tileWidth + (box.columns > 1 ? Math.min(size.gapX * 5, size.gapX + Math.max(0, inner - needed) / (box.columns - 1)) : 0);
  const content = (box.columns - 1) * stepX + tileWidth + 2 * size.left;
  // 放不下、要左右滚时从上往下排：一屏只看得到两列，居中会让前几列上面空一大截
  const lead = (count: number) => (content > room ? 0 : (rows - count) / 2);
  const at: BoxLayout["at"] = {};
  columns.forEach((tiles, c) => tiles.forEach((t, i) => (at[t.key] = { x: size.left + c * stepX, y: size.top + (lead(tiles.length) + i) * step })));
  const lanes = columns.map((tiles, c) => {
    const tops = tiles.map((t) => at[t.key].y);
    const half = (step - tileHeight) / 2;
    return { x: size.left + c * stepX, free: [...tops.map((y) => y - half), ...(tops.length > 0 ? [tops[tops.length - 1] + tileHeight + half] : [])] };
  });
  return { width: Math.max(room, content), height: size.top + rows * step - (step - tileHeight) + size.bottom, tileWidth, tileHeight, compact, at, lanes };
}

/** 往回绕时先往外走多远 */
const TURN = 28;

/** 箭头占的长度：线在方块前面停下 */
export const ARROW = 8;

export function linkPath(layout: BoxLayout, source: string, target: string): { line: string; arrow: string } | null {
  const p = layout.at[source];
  const q = layout.at[target];
  if (!p || !q) return null;
  const y1 = p.y + layout.tileHeight / 2;
  const y2 = q.y + layout.tileHeight / 2;
  const arrow = (x: number, y: number) => `M${x} ${y - 5}l${ARROW} 5-${ARROW} 5z`;
  if (q.x > p.x) {
    const end = q.x - ARROW;
    let [x, y] = [p.x + layout.tileWidth, y1];
    let line = `M${x} ${y}`;
    const to = (nx: number, ny: number) => {
      const bend = (x + nx) / 2;
      line += `C${bend} ${y} ${bend} ${ny} ${nx} ${ny}`;
      [x, y] = [nx, ny];
    };
    // 中间隔着的每一列：从离直线最近的空当过去
    for (const lane of layout.lanes.filter((l) => l.x > p.x && l.x < q.x && l.free.length > 0)) {
      const straight = y1 + ((y2 - y1) * (lane.x - p.x)) / (q.x - p.x);
      const free = lane.free.reduce((best, v) => (Math.abs(v - straight) < Math.abs(best - straight) ? v : best));
      to(lane.x, free);
      line += `H${lane.x + layout.tileWidth}`;
      x = lane.x + layout.tileWidth;
    }
    to(end, y2);
    return { line, arrow: arrow(end, y2) };
  }
  // 同一列里的、往回调的：从右边绕一下，进目标的左边
  const [x1, x2] = [p.x + layout.tileWidth, q.x - ARROW];
  const [out, back, mid] = [x1 + TURN, x2 - TURN, (y1 + y2) / 2 + (y1 === y2 ? layout.tileHeight : 0)];
  return { line: `M${x1} ${y1}C${out} ${y1} ${out} ${mid} ${(x1 + x2) / 2} ${mid}S${back} ${y2} ${x2} ${y2}`, arrow: arrow(x2, y2) };
}

const WIDTH = { min: 1.2, max: 5, unknown: 1.6 };

/** 线的粗细：请求越多越粗（开平方，差几十倍的也都看得见）；说不出来的用中间偏细的 */
export function linkWidth(rps: number | null, busiest: number): number {
  if (rps === null) return WIDTH.unknown;
  if (busiest <= 0) return WIDTH.min;
  return WIDTH.min + (WIDTH.max - WIDTH.min) * Math.sqrt(Math.min(1, rps / busiest));
}
