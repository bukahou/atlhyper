import { describe, expect, it } from "vitest";
import { placeMarks } from "./SpreadLane";

describe("时间轴上几个时刻的字", () => {
  const marks = (...xs: number[]) => xs.map((x) => ({ x, text: "11:22 发现" }));
  it("放得下都放右边；靠右放左边", () => {
    expect(placeMarks(marks(10, 200, 690), 700).map((m) => [m.left, m.hidden])).toEqual([[false, false], [false, false], [true, false]]);
  });
  it("挨得太近、两边都会压到字的只画线", () => {
    expect(placeMarks(marks(20, 30), 60).map((m) => m.hidden)).toEqual([true, true]);
    expect(placeMarks(marks(100, 130), 400).map((m) => [m.left, m.hidden])).toEqual([[true, false], [false, false]]);
  });
});
