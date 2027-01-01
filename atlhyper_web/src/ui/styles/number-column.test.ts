/**
 * 放数字的格子按数字的长短留宽，⛔ 不写死一个只够几位数的宽度：日志条数到七位数、内存「1023.73 MiB」都要写全。
 */
import { readFileSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { longestNumber } from "@/lib/format/number";

const read = (...p: string[]) => readFileSync(path.join(__dirname, "..", "..", ...p), "utf8");
/** 等宽字体 12.5px 一个字约 7.5px */
const CHAR_PX = 7.55;

describe("放数字的格子", () => {
  it("日志左栏：数字那一列按整栏最长的数留宽，一个字不少于实际宽度", () => {
    const perDigit = Number(read("ui", "styles", "pages.css").match(/^\.facet\{grid-template-columns:[^;]*max\(44px,calc\(var\(--digits,5\)\*([\d.]+)px\)\);/m)?.[1]);
    expect(perDigit).toBeGreaterThanOrEqual(CHAR_PX);
    expect(longestNumber([5529, 3913355, 339])).toBe("3,913,355".length);
    expect(longestNumber([])).toBe(1);
  });
  it.each([
    ["节点的 Pod 表", ["app", "(next)", "(shell)", "infra", "nodes", "[name]", "_parts", "NodePodsCard.tsx"]],
    ["Pod 列表", ["ui", "resources", "lists", "pods-services.tsx"]],
  ])("%s：内存用量那一列放得下最长的写法", (_name, file) => {
    const width = Number(read(...file).match(/key: "memory"[^}]*width: "(\d+)px"/)?.[1]);
    expect(width).toBeGreaterThanOrEqual(Math.ceil("1023.73 MiB".length * CHAR_PX));
  });
});
