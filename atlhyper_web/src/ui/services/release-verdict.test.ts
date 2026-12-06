import { describe, expect, it } from "vitest";
import { servicesZh } from "@/i18n/locales/ui-services-zh";
import { releaseVerdictText } from "./release-verdict";

const r = servicesZh.detail.releases;
const units = servicesZh.units;
const limits = { minutes: 15, requests: 30 };

describe("发布后变没变坏的那一句", () => {
  it("变坏：写出哪一项高过平时的上沿", () => {
    const v = { status: "worse" as const, metrics: [{ metric: "errorPct" as const, after: 1, high: 3, worse: false }, { metric: "p99Ms" as const, after: 900, high: 400, worse: true }] };
    expect(releaseVerdictText(v, limits, r, units)).toEqual({ tone: "crit", text: "发布后变坏了：P99 900 毫秒，高过这个服务平时的上沿 400 毫秒" });
  });
  it("没变坏、样本不够、判不了各一句；样本门槛照后端给的写", () => {
    expect(releaseVerdictText({ status: "normal", metrics: [] }, limits, r, units)?.tone).toBe("ok");
    expect(releaseVerdictText({ status: "few_samples", metrics: [] }, limits, r, units)?.text).toBe("发布后还不满 15 分钟或不到 30 个请求，样本不够，只给数不下结论。");
    expect(releaseVerdictText({ status: "no_baseline", metrics: [] }, limits, r, units)?.tone).toBe("");
    expect(releaseVerdictText(null, limits, r, units)).toBeNull();
  });
});
