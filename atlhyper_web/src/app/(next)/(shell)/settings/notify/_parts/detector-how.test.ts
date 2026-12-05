import { describe, expect, it } from "vitest";
import type { Detector } from "@/api/detectors";
import { uiJa } from "@/i18n/locales/ui-ja";
import { uiZh } from "@/i18n/locales/ui-zh";
import { detectorHow } from "./detector-how";

const baseline: Detector = {
  key: "baseline",
  enabled: true,
  opens: "incident",
  params: { sigma: 3, windowSamples: 60, warmupSamples: 100, sigmaFloorPercent: 5, errorRateSigmaFloorPoints: 0.5 },
};

describe("detectorHow", () => {
  it("和平时比：写明标准差的下限（数字取自后端参数），累计重启次数不设下限", () => {
    const zh = detectorHow(baseline, uiZh.notify);
    expect(zh).toContain("偏离超过 3 倍标准差就算异常");
    expect(zh).toContain("波动很小时，标准差至少按平时值的 5% 算");
    expect(zh).toContain("错误率至少 0.5 个百分点");
    expect(zh).toContain("累计重启次数不设下限");

    const ja = detectorHow(baseline, uiJa.notify);
    expect(ja).toContain("平常値の 5%");
    expect(ja).toContain("0.5 ポイント");
    expect(ja).toContain("累計再起動回数");
  });

  it("下限的数字跟着参数变，不写死", () => {
    const zh = detectorHow({ ...baseline, params: { ...baseline.params, sigmaFloorPercent: 8, errorRateSigmaFloorPoints: 1.2 } }, uiZh.notify);
    expect(zh).toContain("平时值的 8% 算");
    expect(zh).toContain("错误率至少 1.2 个百分点");
  });

  it("Agent 失联不足一分钟时写秒", () => {
    expect(detectorHow({ key: "agent_offline", enabled: true, opens: "alert", params: { offlineSeconds: 45 } }, uiZh.notify)).toBe("Agent 超过 45 秒没有上报心跳");
  });
});
