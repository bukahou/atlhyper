import { describe, expect, it } from "vitest";
import { hashTargets } from "./useScrollToHash";

describe("hashTargets", () => {
  it("地址的 hash 逐字指向这一块时才滚", () => {
    expect(hashTargets("#conformance", "conformance")).toBe(true);
    expect(hashTargets("", "conformance")).toBe(false);
    expect(hashTargets("#conformance-x", "conformance")).toBe(false);
    expect(hashTargets("conformance", "conformance")).toBe(false);
    expect(hashTargets("#", "")).toBe(false);
  });
});
