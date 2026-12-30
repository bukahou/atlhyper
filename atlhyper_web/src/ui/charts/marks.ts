/**
 * 图上的竖标记：挤在一起的合成一条，写有几次。一条都不丢，只是画成一条。
 */

/** 竖标记（如发布）：时刻、提示文字、点了做什么、是不是选中的那一个 */
export interface TimeMark {
  t: number;
  label: string;
  on?: boolean;
  onSelect?: () => void;
  /** 直接写在线旁边的字；不给时只在指着时提示 */
  text?: string;
}

/** 画在图上的一条：count 大于 1 时是合成的 */
export interface DrawnMark extends Omit<TimeMark, "t"> {
  x: number;
  count: number;
}

export type MergedMarkText = (count: number, latest: TimeMark) => { label: string; text: string };

/** 几条线落在这么宽的一段里就合成一条（像素） */
const MERGE_WIDTH = 28;
/** 右边空出这么多才写得下「N 次发布」，不够只写 ×N */
const TEXT_ROOM = 64;

/** right 是图的右沿：最后一条的字写不写得下看它 */
export function mergeMarks(marks: TimeMark[], xAt: (t: number) => number | null, merged: MergedMarkText, right = Infinity): DrawnMark[] {
  const placed = marks
    .flatMap((mark) => {
      const x = xAt(mark.t);
      return x === null ? [] : [{ x, mark }];
    })
    .sort((a, b) => a.x - b.x);
  const groups: { x: number; mark: TimeMark }[][] = [];
  for (const p of placed) {
    const last = groups.at(-1);
    if (last && p.x - last[0].x < MERGE_WIDTH) last.push(p);
    else groups.push([p]);
  }
  const xs = groups.map((g) => (g[0].x + g[g.length - 1].x) / 2);
  return groups.map((g, i) => {
    if (g.length === 1) return { ...g[0].mark, x: xs[i], count: 1 };
    const newestFirst = g.map((p) => p.mark).reverse();
    const selected = newestFirst.findIndex((m) => m.on);
    const { label, text } = merged(g.length, newestFirst[0]);
    const roomy = (xs[i + 1] ?? right) - xs[i] >= TEXT_ROOM;
    return {
      x: xs[i],
      count: g.length,
      label,
      text: roomy ? text : `×${g.length}`,
      on: selected >= 0,
      onSelect: newestFirst[0].onSelect && (() => newestFirst[(selected + 1) % newestFirst.length].onSelect?.()),
    };
  });
}

/** 画在图上的几条：给了 merged 的图把挤在一起的合成一条；时间轴以外的不画 */
export function drawMarks(marks: TimeMark[], xAt: (t: number) => number | null, merged: MergedMarkText | undefined, right: number): DrawnMark[] {
  if (merged) return mergeMarks(marks, xAt, merged, right);
  return marks.flatMap((m) => {
    const x = xAt(m.t);
    return x === null ? [] : [{ ...m, x, count: 1 }];
  });
}
