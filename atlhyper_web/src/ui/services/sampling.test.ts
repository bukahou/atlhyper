import { describe, expect, it } from "vitest";
import { servicesEn } from "@/i18n/locales/ui-services-en";
import { servicesJa } from "@/i18n/locales/ui-services-ja";
import { servicesZh } from "@/i18n/locales/ui-services-zh";
import { samplingText } from "./sampling";

describe("samplingText", () => {
  it("全送的不说", () => {
    expect(samplingText(null, servicesZh.sampling, "tag")).toBe("");
    expect(samplingText(undefined, servicesZh.sampling, "detail")).toBe("");
  });

  it("标签写百分之几；悬停分得清是乘回去的还是收到的", () => {
    for (const texts of [servicesZh.sampling, servicesJa.sampling, servicesEn.sampling]) {
      expect(samplingText({ percent: 10, scaled: true }, texts, "tag")).toContain("10%");
      const scaled = samplingText({ percent: 10, scaled: true }, texts, "detail");
      const received = samplingText({ percent: 10, scaled: false }, texts, "detail");
      expect(scaled).toContain("10%");
      expect(received).toContain("10%");
      expect(scaled).not.toBe(received);
    }
  });
});
