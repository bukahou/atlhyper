import { describe, expect, it } from "vitest";
import { nextInLoop } from "./focus-loop";

describe("浮层里按 Tab", () => {
  const stops = ["a", "b", "c"];
  it("中间的照浏览器自己的顺序走", () => {
    expect(nextInLoop(stops, "b", false)).toBeNull();
    expect(nextInLoop(stops, "b", true)).toBeNull();
  });
  it("到头了从另一头接着走，不走到浮层外面", () => {
    expect(nextInLoop(stops, "c", false)).toBe("a");
    expect(nextInLoop(stops, "a", true)).toBe("c");
  });
  it("焦点在浮层本身或外面：往前从头开始，往后从尾开始", () => {
    expect(nextInLoop(stops, null, false)).toBe("a");
    expect(nextInLoop(stops, "elsewhere", true)).toBe("c");
  });
  it("里面没有能停的", () => {
    expect(nextInLoop([], null, false)).toBeNull();
  });
});
