import { describe, expect, it } from "vitest";
import { createEscapeStack } from "./escape-stack";

describe("escape stack", () => {
  it("只有最上面一层响应 Esc；关掉后下面那层接回", () => {
    const s = createEscapeStack();
    const drawer = s.push();
    const modal = s.push();
    expect(s.isTop(modal)).toBe(true);
    expect(s.isTop(drawer)).toBe(false);
    s.remove(modal);
    expect(s.isTop(drawer)).toBe(true);
    s.remove(drawer);
    expect(s.isTop(drawer)).toBe(false);
  });

  it("先关下面的层不影响上面的层", () => {
    const s = createEscapeStack();
    const a = s.push();
    const b = s.push();
    s.remove(a);
    expect(s.isTop(b)).toBe(true);
  });
});
