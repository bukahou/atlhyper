import { describe, expect, it } from "vitest";
import { asOfText } from "./as-of";

describe("asOfText", () => {
  const now = new Date(2026, 11, 23, 14, 40);
  it("写后端给的数据时刻，不写现在", () => {
    expect(asOfText({ to: new Date(2026, 11, 23, 14, 32).toISOString() }, "数据截至 {time}", now)).toBe("数据截至 12-23 14:32");
  });
  it("旧版主控没给：不写", () => {
    expect(asOfText(undefined, "数据截至 {time}", now)).toBe("");
  });
});
