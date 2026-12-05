import { describe, expect, it } from "vitest";
import type { CapacityForecast } from "@/api/capacity";
import { capacityZh } from "@/i18n/locales/ui-capacity-zh";
import { amountText, etaText, forecastLabel, forecastSub, forecastTag, resourceBar, weeklyText } from "./capacity-text";

const base: CapacityForecast = {
  key: "volume:data:db", kind: "volume", subject: { namespace: "data", name: "db" }, mount: "", capacityBytes: 20 * 1024 ** 3, usedBytes: 0,
  nowPct: 78, fullPct: 100, weeklyGrowthPct: 8.9, days: 30, eta: { state: "days", days: 17.3, earliest: "", latest: "" }, tone: "warn",
};
const s = capacityZh;

describe("容量的显示格式", () => {
  it("名字与副标题按种类", () => {
    expect(forecastLabel(base, s)).toBe("db 的存储卷");
    expect(forecastSub(base, s)).toBe("data · 20 GB");
    expect(forecastLabel({ ...base, kind: "pod_slots" }, s)).toBe("集群还能再放多少 Pod");
    const disk: CapacityForecast = { ...base, key: "node_disk:node-06", kind: "node_disk", subject: { namespace: "", name: "node-06" }, mount: "/", fullPct: 90, capacityBytes: 454 * 1024 ** 3 };
    expect(forecastLabel(disk, s)).toBe("node-06 的系统盘（/）");
    expect(forecastSub(disk, s)).toBe("454 GB · 用到 90% 算满（kubelet 默认的驱逐线）");
  });
  it("多久用完：两个月以内按天，再往后按月", () => {
    expect(etaText(base, s)).toBe("约 17 天");
    expect(etaText({ ...base, eta: { ...base.eta, days: 184 } }, s)).toBe("约 6 个月");
    expect(etaText({ ...base, eta: { state: "insufficient_data", days: null, earliest: "", latest: "" } }, s)).toBe("数据还不够");
    expect(etaText({ ...base, eta: { state: "already", days: null, earliest: "", latest: "" } }, s)).toBe("已经满了");
  });
  it("标签跟着后端给的 tone", () => {
    expect(forecastTag(base)).toEqual({ tone: "warn", key: "warn" });
    expect(forecastTag({ ...base, tone: "", eta: { state: "insufficient_data", days: null, earliest: "", latest: "" } }).key).toBe("insufficient");
    expect(forecastTag({ ...base, tone: "" }).key).toBe("ok");
  });
  it("每周涨：不涨时写不涨，数据不够时一条横线", () => {
    expect(weeklyText(base, s)).toBe("8.9%");
    expect(weeklyText({ ...base, weeklyGrowthPct: -0.2 }, s)).toBe("不涨");
    expect(weeklyText({ ...base, weeklyGrowthPct: null }, s)).toBe("—");
  });
  it("量与量条", () => {
    expect(amountText("cpu", 0.45, s)).toBe("0.45 核");
    expect(amountText("memory", 448 * 1024 ** 2, s)).toBe("448 MB");
    const bar = resourceBar({ request: 512, limit: 1024, p95: 256, max: 300, verdict: "over" });
    expect(bar).toEqual({ usePct: 25, reqPct: 50, tone: "" });
    expect(resourceBar({ request: null, limit: null, p95: 100, max: 100, verdict: "no_request" }).reqPct).toBeNull();
    expect(resourceBar({ request: 500, limit: 512, p95: 498, max: 510, verdict: "tight" }).tone).toBe("crit");
  });
});
