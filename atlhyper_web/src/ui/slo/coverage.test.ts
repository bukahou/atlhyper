import { describe, expect, it } from "vitest";
import { coverageMark, coverageNote, type BackendCoverage, type CoverageTexts } from "./coverage";
import { sloZh } from "@/i18n/locales/ui-slo-zh";
import { sloJa } from "@/i18n/locales/ui-slo-ja";

const missingOne: BackendCoverage = {
  window: "1h",
  included: 1,
  expected: 2,
  missing: [{ serviceKey: "shop-checkout-80", namespace: "shop", serviceName: "checkout", reason: "no_samples" }],
  basis: "observed_backends",
  unattributed: 0,
};

const nameOf = (ref: { name: string }) => `[${ref.name}]`;

describe("coverageNote", () => {
  const t: CoverageTexts = sloZh.coverage;
  it("缺一个后端、没采到：写已观测的几个、应有几个、缺的原因", () => {
    const s = coverageNote(missingOne, "最近 1 小时", t, nameOf);
    expect(s).toContain("1");
    expect(s).toContain("2");
    expect(s).toContain("[checkout]");
    expect(s).toContain(t.reasons.no_samples);
  });
  it("零流量：口径是整个入口，原因写没有请求", () => {
    const s = coverageNote({ ...missingOne, basis: "all_backends", missing: [{ ...missingOne.missing[0]!, reason: "zero_traffic" }] }, "x", t, nameOf);
    expect(s).toContain(t.reasons.zero_traffic);
    expect(s).not.toBe(coverageNote(missingOne, "x", t, nameOf));
  });
  it("归不到域名的后端只在口径是已观测时补一句", () => {
    expect(coverageNote({ ...missingOne, unattributed: 3 }, "x", t, nameOf)).toContain("3");
  });
  it("没有缺的、或不知道（旧版 Agent）时不写", () => {
    expect(coverageNote({ ...missingOne, included: 2, missing: [], basis: "all_backends" }, "x", t, nameOf)).toBe("");
    expect(coverageNote(null, "x", t, nameOf)).toBe("");
  });
  it("一个都没有读到：说没有读到过谁的请求，不写「0 个」", () => {
    const s = coverageNote({ ...missingOne, included: 0, expected: 1 }, "最近 7 天", t, nameOf);
    expect(s).toBe("最近 7 天没有读到过 [checkout] 的请求，说不出这个网址好不好。");
  });
  it("看到了、只是没有请求的不写：读数那里已经写着没有请求", () => {
    expect(coverageNote({ ...missingOne, included: 0, expected: 1, basis: "all_backends", missing: [{ ...missingOne.missing[0]!, reason: "zero_traffic" }] }, "x", t, nameOf)).toBe("");
  });
  it("认不出是哪个服务时写路由里的编号", () => {
    expect(coverageNote({ ...missingOne, missing: [{ ...missingOne.missing[0]!, namespace: "", serviceName: "" }] }, "x", t, nameOf)).toContain("shop-checkout-80");
  });
  it("中日文的原因码都有文案", () => {
    for (const code of ["zero_traffic", "no_samples"] as const) {
      expect(sloZh.coverage.reasons[code]).toBeTruthy();
      expect(sloJa.coverage.reasons[code]).toBeTruthy();
    }
  });
});

describe("coverageMark", () => {
  it("读数没算上谁就写谁的名字；一个都没读到、或都算上了时不写", () => {
    expect(coverageMark(missingOne, sloZh.coverage, nameOf)).toBe("没算上 [checkout]");
    expect(coverageMark({ ...missingOne, included: 0, expected: 1 }, sloZh.coverage, nameOf)).toBe("");
    expect(coverageMark({ ...missingOne, basis: "all_backends" }, sloZh.coverage, nameOf)).toBe("");
    expect(coverageMark(null, sloZh.coverage, nameOf)).toBe("");
  });
});
