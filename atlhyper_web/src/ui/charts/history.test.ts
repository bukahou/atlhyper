import { describe, expect, it } from "vitest";
import { cellAt, cellRuns, drawnSpan, historyGeometry, storedCells, type HistoryCell } from "./history";

const DAY = 86400_000;
const cell = (day: number, v: number, lo?: number, hi?: number): HistoryCell => ({ t: day * DAY, v, lo, hi });

describe("主控存着的历史怎么画", () => {
  it("接口的点 → 格子：最低、最高、有数的小时数没有就不带", () => {
    expect(storedCells([{ timestamp: "1970-01-02T00:00:00Z", value: 3, min: 1, max: 9, hours: 14 }, { timestamp: "1970-01-03T00:00:00Z", value: 4 }])).toEqual([{ t: DAY, v: 3, lo: 1, hi: 9, hours: 14 }, { t: 2 * DAY, v: 4 }]);
    expect(storedCells(undefined)).toEqual([]);
  });

  it("挨着的连成一段，中间缺了一格就断开", () => {
    expect(cellRuns([cell(1, 1), cell(2, 1), cell(4, 1), cell(5, 1), cell(9, 1)], DAY).map((r) => r.map((c) => c.t / DAY))).toEqual([[1, 2], [4, 5], [9]]);
    expect(cellRuns([], DAY)).toEqual([]);
  });

  it("指着哪一刻看哪一格：没有指着时是最近一格，那一格没有数时没有", () => {
    const cells = [cell(1, 10), cell(2, 20), cell(5, 50)];
    expect([cellAt(cells, null, DAY)?.v, cellAt(cells, 1.9 * DAY, DAY)?.v, cellAt(cells, 2 * DAY, DAY)?.v, cellAt(cells, 3 * DAY, DAY), cellAt([], null, DAY)]).toEqual([50, 10, 20, undefined, undefined]);
  });

  it("一格从它的起点画到终点：只有一格的也看得见，断开的不连过去", () => {
    const g = historyGeometry([[cell(0, 50), cell(1, 100), cell(4, 50)]], 500, 128, { stepMs: DAY, span: { from: 0, to: 5 * DAY }, yMax: 100 })!;
    // 上面留 8、下面留 20：100 在 8，50 在 58
    expect(g.lines).toEqual(["M0.0,58.0L50.0,58.0L150.0,8.0L200.0,8.0M400.0,58.0L500.0,58.0"]);
    expect(g.bands).toEqual([""]);
  });

  it("最低到最高是一条带，也在断开处断开；最高的定坐标轴的上限", () => {
    const g = historyGeometry([[cell(0, 50, 0, 100), cell(2, 50, 50, 100)]], 300, 128, { stepMs: DAY, span: { from: 0, to: 3 * DAY } })!;
    expect(g.bands[0]).toBe("M0.0,8.0L100.0,8.0L100.0,108.0L0.0,108.0ZM200.0,8.0L300.0,8.0L300.0,58.0L200.0,58.0Z");
    expect(g.yTicks.map((k) => k.v)).toEqual([50, 100]);
  });

  it("还没有数的那一截留空，写出到哪里为止；最后一格还没过完时不画出图外", () => {
    const g = historyGeometry([[cell(3, 1), cell(4, 1)]], 450, 128, { stepMs: DAY, span: { from: 0, to: 4.5 * DAY } })!;
    expect(g.blankTo).toBe(300);
    expect(g.lines[0].endsWith("L450.0,8.0")).toBe(true);
  });

  it("指针落在哪里就是哪一格；落在断开的地方是最近的一格", () => {
    const g = historyGeometry([[cell(0, 1), cell(1, 1), cell(4, 1)]], 500, 128, { stepMs: DAY, span: { from: 0, to: 5 * DAY } })!;
    expect([g.cellAtX(10), g.cellAtX(199), g.cellAtX(230), g.cellAtX(390)].map((t) => t / DAY)).toEqual([0, 1, 1, 4]);
    expect([g.xAt(DAY), g.xAt(9 * DAY)]).toEqual([150, null]);
    expect([g.xOf(DAY), g.xOf(9 * DAY)]).toEqual([100, null]);
  });

  it("今天那一格才过了几小时、只有窄窄一条：指着它就是它，不归到昨天", () => {
    const g = historyGeometry([[cell(0, 1), cell(1, 1)]], 100, 128, { stepMs: DAY, span: { from: 0, to: 1.1 * DAY } })!;
    expect([g.cellAtX(92), g.cellAtX(89)].map((t) => t / DAY)).toEqual([1, 0]);
  });

  it("一格都没有、宽度还没量出来时不画", () => {
    expect(historyGeometry([[]], 500, 128, { stepMs: DAY, span: { from: 0, to: DAY } })).toBeNull();
    expect(historyGeometry([[cell(0, 1)]], 0, 128, { stepMs: DAY, span: { from: 0, to: DAY } })).toBeNull();
  });
});

describe("横轴画多长", () => {
  const at = (d: number) => new Date(d * DAY).toISOString();
  it("有数的占到三分之一以上：照选的那一段", () => {
    expect(drawnSpan(at(0), at(90), at(60), DAY)).toEqual({ from: 0, to: 90 * DAY, shortened: false });
    expect(drawnSpan(at(0), at(90), undefined, DAY)).toEqual({ from: 0, to: 90 * DAY, shortened: false });
  });
  it("刚装上没几天：空着的最多占三分之二，图从近一点画起", () => {
    expect(drawnSpan(at(0), at(365), at(358), DAY)).toEqual({ from: 344 * DAY, to: 365 * DAY, shortened: true });
  });
  it("只有几个小时也至少画七格", () => {
    expect(drawnSpan(at(0), at(365), at(364.9), DAY)).toEqual({ from: 358 * DAY, to: 365 * DAY, shortened: true });
  });
});
