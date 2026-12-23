import { readFileSync, readdirSync } from "node:fs";
import path from "node:path";
import { describe, expect, it } from "vitest";
import { rangeUseStore } from "./range-use";

describe("顶栏的时间范围有没有人用", () => {
  it("有一个块在用就算；都离开了才算没有", () => {
    const { enter, leave } = rangeUseStore.getState();
    enter();
    enter();
    leave();
    expect(rangeUseStore.getState().users).toBe(1);
    leave();
    expect(rangeUseStore.getState().users).toBe(0);
  });

  it("只读值、不登记的取法只给外壳用：页面里的块用它就不会让顶栏显示时间", () => {
    const root = path.join(__dirname, "../..");
    const files = readdirSync(root, { recursive: true, encoding: "utf8" }).filter((f) => /\.tsx?$/.test(f) && !/\.test\./.test(f));
    const readers = files.filter((f) => readFileSync(path.join(root, f), "utf8").includes("useUiRangeValue("));
    expect(readers.map((f) => f.split(path.sep).join("/")).sort()).toEqual(["ui/hooks/useUiRange.ts", "ui/shell/RangeFilter.tsx", "ui/shell/RangeRetentionNote.tsx", "ui/shell/Topbar.tsx", "ui/shell/pops.tsx"]);
  });
});
