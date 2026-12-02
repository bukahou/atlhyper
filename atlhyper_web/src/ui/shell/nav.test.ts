import { describe, expect, it } from "vitest";
import { isCurrent } from "./nav";

describe("isCurrent", () => {
  it("总览只认本页", () => {
    expect(isCurrent("/", "/")).toBe(true);
    expect(isCurrent("/services", "/")).toBe(false);
  });
  it("子页面算在上一级下面，前缀相同的别的页不算", () => {
    expect(isCurrent("/services/map", "/services")).toBe(true);
    expect(isCurrent("/services", "/services")).toBe(true);
    expect(isCurrent("/servicesx", "/services")).toBe(false);
  });
});
