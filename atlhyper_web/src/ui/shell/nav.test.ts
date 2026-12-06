import { describe, expect, it } from "vitest";
import { isCurrent, NAV } from "./nav";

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

describe("NAV", () => {
  it("「变更」紧跟在「事件」下面，指到全集群的变更页", () => {
    const keys = NAV.map((n) => n.key);
    expect(keys.indexOf("changes")).toBe(keys.indexOf("incidents") + 1);
    expect(NAV.find((n) => n.key === "changes")?.href).toBe("/changes");
  });
});
