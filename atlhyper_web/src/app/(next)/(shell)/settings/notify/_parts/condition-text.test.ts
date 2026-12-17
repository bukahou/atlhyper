import { describe, expect, it } from "vitest";
import { targetText, valueText, whatText, type ConditionCopy } from "./condition-text";

const copy: ConditionCopy = {
  target: { service: "服务 {ns}/{name}", serviceEnv: "服务 {ns}/{name}（{env}）", envUnlabeled: "未标环境", podAll: "命名空间 {ns} 里的 Pod", podWorkload: "{ns}/{name} 的 Pod", nodeAll: "所有节点", node: "节点 {name}", host: "域名 {name}", errorGroup: "一种错误 {name}", pvcAll: "命名空间 {ns} 里的存储卷", pvc: "存储卷 {ns}/{name}" },
  metrics: { "service.error_rate": "错误率" },
  units: { percent: "%", ms: " ms", rps: " 次/秒", celsius: " ℃", count: " 次", days: " 天" },
  ops: { gt: "高于", lt: "低于" },
  what: "{metric}{op} {value}",
  forText: "，并持续 {d}",
};

describe("condition-text", () => {
  it("按单位定小数位", () => {
    expect(valueText(3.456, "percent", copy)).toBe("3.5%");
    expect(valueText(120.4, "ms", copy)).toBe("120 ms");
    expect(valueText(0.5, "rps", copy)).toBe("0.50 次/秒");
  });
  it("次数与天数不带小数，域名照写", () => {
    expect(valueText(4, "count", copy)).toBe("4 次");
    expect(valueText(13.6, "days", copy)).toBe("14 天");
    expect(targetText({ kind: "host", namespace: "", name: "shop.example.com" }, copy)).toBe("域名 shop.example.com");
    // 服务条件：不带环境的（以前建的、各环境都算）照旧；带了写出是哪个环境，空串是未标环境
    expect(targetText({ kind: "service", namespace: "shop", name: "checkout" }, copy)).toBe("服务 shop/checkout");
    expect(targetText({ kind: "service", namespace: "shop", name: "checkout", env: "dev" }, copy)).toBe("服务 shop/checkout（dev）");
    expect(targetText({ kind: "service", namespace: "shop", name: "checkout", env: "" }, copy)).toBe("服务 shop/checkout（未标环境）");
    expect(targetText({ kind: "pvc", namespace: "data", name: "" }, copy)).toBe("命名空间 data 里的存储卷");
    expect(targetText({ kind: "pvc", namespace: "data", name: "db-0" }, copy)).toBe("存储卷 data/db-0");
  });
  it("看谁", () => {
    expect(targetText({ kind: "pod", namespace: "data", name: "" }, copy)).toBe("命名空间 data 里的 Pod");
    expect(targetText({ kind: "pod", namespace: "data", name: "db" }, copy)).toBe("data/db 的 Pod");
    expect(targetText({ kind: "node", namespace: "", name: "" }, copy)).toBe("所有节点");
  });
  it("什么情况：持续 0 秒不写持续", () => {
    const c = { metric: "service.error_rate" as const, op: "gt" as const, threshold: { value: 5, unit: "percent" as const }, forSeconds: 300 };
    expect(whatText(c, copy, (s) => `${s / 60} 分钟`)).toBe("错误率高于 5.0%，并持续 5 分钟");
    expect(whatText({ ...c, forSeconds: 0 }, copy, () => "x")).toBe("错误率高于 5.0%");
  });
});
