import { describe, expect, it } from "vitest";
import type { CapacityForecast } from "@/api/capacity";
import { capacityZh } from "@/i18n/locales/ui-capacity-zh";
import { amountText, diskVolumesText, etaReason, etaText, forecastLabel, forecastSub, forecastTag, jumpsText, resourceBar, weeklyText } from "./capacity-text";

const base: CapacityForecast = {
  key: "volume:data:db", kind: "volume", subject: { namespace: "data", name: "db" }, mount: "", capacityBytes: 20 * 1024 ** 3, usedBytes: 0,
  nowPct: 78, fullPct: 100, weeklyGrowthPct: 8.9, days: 30, eta: { state: "days", days: 17.3, earliest: "", latest: "" }, tone: "warn",
  nowSource: "live", jumps: [],
};
const s = capacityZh;

describe("容量的显示格式", () => {
  it("名字与副标题按种类", () => {
    expect(forecastLabel(base, s)).toBe("db 的存储卷");
    expect(forecastSub(base, s)).toBe("data · 20 GiB");
    expect(forecastLabel({ ...base, kind: "pod_slots" }, s)).toBe("集群还能再放多少 Pod");
    const disk: CapacityForecast = { ...base, key: "node_disk:node-06", kind: "node_disk", subject: { namespace: "", name: "node-06" }, mount: "/", fullPct: 90, capacityBytes: 454 * 1024 ** 3 };
    expect(forecastLabel(disk, s)).toBe("node-06 的系统盘（/）");
    expect(forecastSub(disk, s)).toBe("454 GiB · 用到 90% 算满（kubelet 默认的驱逐线）");
  });
  it("多久用完：两个月以内按天，再往后按月", () => {
    expect(etaText(base, s)).toBe("约 17 天");
    expect(etaText({ ...base, eta: { ...base.eta, days: 184 } }, s)).toBe("约 6 个月");
    expect(etaText({ ...base, eta: { state: "insufficient_data", days: null, earliest: "", latest: "" } }, s)).toBe("数据还不够");
    expect(etaText({ ...base, eta: { state: "already", days: null, earliest: "", latest: "" } }, s)).toBe("已经满了");
  });
  it("数据不够、刚跳上去：一句原因，标签同为待观察", () => {
    const insufficient = { ...base, tone: "", days: 5, weeklyGrowthPct: null, eta: { state: "insufficient_data", days: null, earliest: "", latest: "" } } as CapacityForecast;
    expect(etaReason(insufficient, 7, s)).toBe("有 5 天的数据，满 7 天才估多久用满");
    const jumped = { ...base, tone: "", weeklyGrowthPct: null, eta: { state: "after_jump", days: null, earliest: "", latest: "" } } as CapacityForecast;
    expect(etaReason(jumped, 7, s)).toBe("跳变后数据还不够，先不估多久用满");
    expect(etaText(jumped, s)).toBe("先不估");
    expect(forecastTag(jumped).key).toBe("insufficient");
    expect(etaReason(base, 7, s)).toBeNull();
  });
  it("跳变单独说，不算进涨速", () => {
    const f = { ...base, jumps: [{ day: "2026-12-05", deltaPct: 37.4, live: false }, { day: "2026-12-05", deltaPct: -36.4, live: true }] } as CapacityForecast;
    expect(jumpsText(f, s)).toBe("12-05 涨了 37.4 个百分点，之后又降了 36.4 个百分点（现在的读数） · 一次性的跳变，不算进涨速");
    expect(jumpsText({ ...base, jumps: [{ day: "2026-11-30", deltaPct: -12, live: false }] } as CapacityForecast, s)).toBe("11-30 降了 12 个百分点 · 一次性的跳变，不算进涨速");
    expect(jumpsText(base, s)).toBeNull();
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
    expect(amountText("memory", 448 * 1024 ** 2, s)).toBe("448 MiB");
    const bar = resourceBar({ request: 512, limit: 1024, p95: 256, max: 300, verdict: "over", throttledPct: null });
    expect(bar).toEqual({ usePct: 25, reqPct: 50, tone: "" });
    expect(resourceBar({ request: null, limit: null, p95: 100, max: 100, verdict: "no_request", throttledPct: null }).reqPct).toBeNull();
    expect(resourceBar({ request: 500, limit: 512, p95: 498, max: 510, verdict: "tight", throttledPct: null }).tone).toBe("crit");
  });
});

describe("K8s 报的是整块盘用量的卷", () => {
  const disk: CapacityForecast = { ...base, key: "node_disk:node-06", kind: "node_disk", subject: { namespace: "", name: "node-06" }, mount: "/" };
  it("写在它们所在的那块盘上", () => {
    expect(diskVolumesText({ ...disk, diskVolumes: ["data/cache", "data/db"] }, s, "、")).toBe("同一块盘上有 2 个卷（data/cache、data/db），K8s 给它们报的都是整块盘的用量，不单独算");
    expect(diskVolumesText(disk, s, "、")).toBeNull();
    expect(diskVolumesText({ ...disk, diskVolumes: ["a/1", "a/2", "a/3", "a/4", "a/5"] }, s, "、")).toContain("5 个卷（a/1、a/2、a/3、a/4…）");
  });
  it("那块盘没有自己的一项时写在列着的卷上；自己有大小的卷不写", () => {
    expect(diskVolumesText({ ...base, diskVolumes: ["data/db"] }, s, "、")).toBe("这是整块盘的用量，K8s 没有报这个卷自己用了多少");
    expect(diskVolumesText({ ...base, diskVolumes: ["data/db", "data/media"] }, s, "、")).toContain("同一块盘上有 1 个卷（data/media）");
    expect(diskVolumesText(base, s, "、")).toBeNull();
  });
});
