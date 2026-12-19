/**
 * 容量建议暂不可用的每一个原因（规格里的 RightsizingUnavailable.code）、生成方案被拒的几种原因码，中日文都有自己的说明，
 * 不落到笼统的「没有这一项」「请重试」。
 */
import { describe, expect, it } from "vitest";
import type { components } from "@/types/api.gen";
import { capacityZh } from "./ui-capacity-zh";
import { capacityJa } from "./ui-capacity-ja";

type UnavailableCode = components["schemas"]["RightsizingUnavailable"]["code"];

/** Record 的键由类型逼着列全：规格加了原因而这里没加，类型检查就不过 */
const UNAVAILABLE: Record<UnavailableCode, true> = { outdated: true, expired: true, clock_ahead: true, params_changed: true };
const PROPOSE_REJECTED = ["suggestion_stale", "no_snapshot", "target_missing", "lower_unproven"] as const;

describe("容量建议暂不可用与生成方案被拒的说明", () => {
  for (const [lang, c] of [["zh", capacityZh], ["ja", capacityJa]] as const) {
    it(`${lang}：每个原因都有`, () => {
      const unavailable = c.rightsizing.unavailable as Record<string, string>;
      for (const code of Object.keys(UNAVAILABLE)) expect(unavailable[code], code).toBeTruthy();
      expect(unavailable.expired).toContain("{validUntil}");
      const rejected = c.rightsizing.proposeFailed as Record<string, string>;
      for (const code of PROPOSE_REJECTED) expect(rejected[code], code).toBeTruthy();
    });
  }
});

type HeldReason = components["schemas"]["RightsizingHeld"]["reason"];
const HELD: Record<HeldReason, true> = { no_hourly: true, short: true, gaps: true, replica: true };

describe("没给调低申请的原因", () => {
  for (const [lang, c] of [["zh", capacityZh], ["ja", capacityJa]] as const) {
    it(`${lang}：每个原因都有，估算那一行带建议值与省下的`, () => {
      for (const code of Object.keys(HELD) as HeldReason[]) expect(c.rightsizing.lowerHeld[code], code).toContain("{container}");
      expect(c.rightsizing.lowerHeld.gaps).toContain("{pct}");
      expect(c.rightsizing.lowerHeld.replica).toContain("{uncovered}");
      expect(c.rightsizing.lowerEstimate).toContain("{to}");
    });
  }
});
