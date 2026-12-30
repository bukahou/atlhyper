import { describe, expect, it } from "vitest";
import { mergeBars } from "./SparkBars";

describe("一行里的小柱子", () => {
  it("放得下时一格一根", () => expect(mergeBars([1, 0, 3], 30)).toEqual([1, 0, 3]));
  it("太多时挨着的加在一起，次数一个不少", () => {
    const got = mergeBars(Array.from({ length: 100 }, () => 1), 30);
    expect(got.length).toBeLessThanOrEqual(30);
    expect(got.reduce((a, b) => a + b, 0)).toBe(100);
  });
});
