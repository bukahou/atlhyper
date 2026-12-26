import { describe, expect, it } from "vitest";
import { servicesZh } from "@/i18n/locales/ui-services-zh";
import { releaseVerdictText } from "./release-verdict";

const r = servicesZh.detail.releases;
const units = servicesZh.units;
const limits = { minutes: 15, requests: 30 };

describe("发布后变没变坏的那一句", () => {
  it("变坏：写出哪一项高过平时的上沿", () => {
    const v = { status: "worse" as const, metrics: [{ metric: "errorPct" as const, after: 1, high: 3, worse: false, already: false }, { metric: "p99Ms" as const, after: 900, high: 400, worse: true, already: false }] };
    expect(releaseVerdictText(v, limits, r, units)).toEqual({ tone: "crit", text: "发布后变坏了：P99 900 毫秒，高过发布那时这个服务平时的上沿 400 毫秒" });
  });
  it("发布前就高过平时的：不说这次发布变坏，说之后没有更高，或回来了", () => {
    const m = { metric: "p99Ms" as const, after: 1100, high: 300, worse: false, already: true };
    expect(releaseVerdictText({ status: "already", metrics: [{ metric: "errorPct", after: 0.1, high: 1, worse: false, already: false }, m] }, limits, r, units)).toEqual({ tone: "", text: "发布前就已经高过平时了，之后没有明显更高，不是这次发布带来的：P99 1.1 秒，高过发布那时这个服务平时的上沿 300 毫秒" });
    expect(releaseVerdictText({ status: "better", metrics: [{ ...m, after: 90 }] }, limits, r, units)).toEqual({ tone: "ok", text: "发布前高过平时，发布后回到了这个服务平时的范围以内：P99。" });
  });
  it("没变坏、样本不够、判不了各一句；样本门槛照后端给的写", () => {
    expect(releaseVerdictText({ status: "normal", metrics: [] }, limits, r, units)?.tone).toBe("ok");
    expect(releaseVerdictText({ status: "few_samples", metrics: [] }, limits, r, units)?.text).toBe("发布后还不满 15 分钟或不到 30 个请求，样本不够，只给数不下结论。");
    expect(releaseVerdictText({ status: "no_baseline", metrics: [] }, limits, r, units)?.tone).toBe("");
    expect(releaseVerdictText(null, limits, r, units)).toBeNull();
  });
  it("没变坏：列出的几项放在句末（中文里拉丁字母与汉字不挤在一起）", () => {
    const m = (metric: "errorPct" | "p99Ms") => ({ metric, after: 1, high: 3, worse: false, already: false });
    expect(releaseVerdictText({ status: "normal", metrics: [m("errorPct"), m("p99Ms")] }, limits, r, units)?.text).toBe("发布后仍在这个服务平时的范围以内：错误率、P99。");
    expect(releaseVerdictText({ status: "normal", metrics: [m("p99Ms")] }, limits, r, units)?.text).toBe("发布后仍在这个服务平时的范围以内：P99。");
  });
  it("没记下发布当时的平时范围（记这一项之前的发布）：只给数，说明为什么", () => {
    expect(releaseVerdictText({ status: "not_recorded", metrics: [] }, limits, r, units)).toEqual({ tone: "", text: "这次发布没有记下当时的平时范围，只给数不下结论。" });
  });
});
