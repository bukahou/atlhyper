import { describe, expect, it } from "vitest";
import { mergeMarks, type TimeMark } from "./marks";

const HOUR = 3_600_000;
const mark = (h: number, over: Partial<TimeMark> = {}): TimeMark => ({ t: h * HOUR, label: `${h} 点`, ...over });
/** 一小时 2 像素：7 天约 336 像素，和页面上一张图差不多宽 */
const xAt = (t: number) => (t / HOUR) * 2;
const merged = (n: number, latest: TimeMark) => ({ label: `${n} 次，最近 ${latest.label}`, text: `${n} 次` });

describe("mergeMarks", () => {
  it("隔得开的一条是一条", () => {
    const out = mergeMarks([mark(0), mark(40), mark(100)], xAt, merged);
    expect(out.map((m) => [m.x, m.label])).toEqual([[0, "0 点"], [80, "40 点"], [200, "100 点"]]);
  });

  it("一周 31 次发布：合成不多的几条，次数一次不少，线与线之间留得开", () => {
    const marks = Array.from({ length: 31 }, (_, i) => mark(168 - i * 5.4));
    const out = mergeMarks(marks, xAt, merged);
    expect(out.length).toBeLessThanOrEqual(12);
    const total = out.reduce((n, m) => n + m.count, 0);
    expect(total).toBe(31);
    const xs = out.map((m) => m.x);
    for (let i = 1; i < xs.length; i++) expect(xs[i] - xs[i - 1]).toBeGreaterThanOrEqual(14);
    expect(out[0].label).toBe(`${out[0].count} 次，最近 ${marks[31 - out[0].count].label}`);
  });

  it("写得下字的才写字，写不下只写次数", () => {
    const out = mergeMarks([mark(0), mark(1), mark(60), mark(61), mark(75), mark(76)], xAt, merged);
    expect(out.map((m) => m.text)).toEqual(["2 次", "×2", "2 次"]);
  });

  it("点一下选最近的一次；已经选着里面的一次时换到更早的一次，到头再回来", () => {
    const picked: string[] = [];
    const at = (h: number, on = false) => mark(h, { on, onSelect: () => picked.push(`${h}`) });
    mergeMarks([at(3), at(2), at(1)], xAt, merged)[0].onSelect!();
    const second = mergeMarks([at(3, true), at(2), at(1)], xAt, merged)[0];
    expect(second.on).toBe(true);
    second.onSelect!();
    mergeMarks([at(3), at(2), at(1, true)], xAt, merged)[0].onSelect!();
    expect(picked).toEqual(["3", "2", "3"]);
  });

  it("落在图外的不画", () => {
    expect(mergeMarks([mark(5)], () => null, merged)).toEqual([]);
  });
});
