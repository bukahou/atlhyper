import { describe, expect, it } from "vitest";
import { isCurrent, NAV, needsTelemetry } from "./nav";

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

describe("needsTelemetry", () => {
  it("整页靠遥测的页与它们的子页；总览、事件、变更、基础设施、提问、设置不算", () => {
    for (const path of ["/services", "/services/map", "/services/shop/checkout", "/errors", "/errors/abc", "/ai-apps", "/logs", "/traces", "/traces/abc", "/slo"]) expect(needsTelemetry(path), path).toBe(true);
    for (const path of ["/", "/incidents", "/incidents/abc", "/changes", "/infra", "/infra/capacity", "/infra/nodes/node-1", "/ask", "/settings/ai", "/servicesx"]) expect(needsTelemetry(path), path).toBe(false);
  });
});
