import { describe, expect, it } from "vitest";
import { coverageNote, type BackendCoverage, type CoverageTexts } from "./coverage";
import { sloZh } from "@/i18n/locales/ui-slo-zh";
import { sloJa } from "@/i18n/locales/ui-slo-ja";

const missingOne: BackendCoverage = {
  window: "1h",
  included: 1,
  expected: 2,
  missing: [{ serviceKey: "shop/checkout", reason: "no_samples" }],
  basis: "observed_backends",
  unattributed: 0,
};

describe("coverageNote", () => {
  const t: CoverageTexts = sloZh.coverage;
  it("缺一个后端、没采到：写已观测的几个、应有几个、缺的原因", () => {
    const s = coverageNote(missingOne, "最近 1 小时", t);
    expect(s).toContain("1");
    expect(s).toContain("2");
    expect(s).toContain("shop/checkout");
    expect(s).toContain(t.reasons.no_samples);
  });
  it("零流量：口径是整个入口，原因写没有请求", () => {
    const s = coverageNote({ ...missingOne, basis: "all_backends", missing: [{ serviceKey: "shop/checkout", reason: "zero_traffic" }] }, "x", t);
    expect(s).toContain(t.reasons.zero_traffic);
    expect(s).not.toBe(coverageNote(missingOne, "x", t));
  });
  it("归不到域名的后端只在口径是已观测时补一句", () => {
    expect(coverageNote({ ...missingOne, unattributed: 3 }, "x", t)).toContain("3");
  });
  it("没有缺的、或不知道（旧版 Agent）时不写", () => {
    expect(coverageNote({ ...missingOne, included: 2, missing: [], basis: "all_backends" }, "x", t)).toBe("");
    expect(coverageNote(null, "x", t)).toBe("");
  });
  it("中日文的原因码都有文案", () => {
    for (const code of ["zero_traffic", "no_samples"] as const) {
      expect(sloZh.coverage.reasons[code]).toBeTruthy();
      expect(sloJa.coverage.reasons[code]).toBeTruthy();
    }
  });
});
