/**
 * 指令失败的每一个类别（规格里的 ObserveFailureCode）在审计详情与操作提示里都有自己的说明，不落到笼统的「执行失败」。
 */
import { describe, expect, it } from "vitest";
import type { components } from "@/types/api.gen";
import { uiZh } from "./ui-zh";
import { uiJa } from "./ui-ja";

type ObserveFailureCode = components["schemas"]["ObserveFailureCode"];

/** Record 的键由类型逼着列全：规格加了类别而这里没加，类型检查就不过 */
const CODES: Record<ObserveFailureCode, true> = {
  not_configured: true,
  invalid_params: true,
  timeout: true,
  unavailable: true,
  rejected: true,
  forbidden: true,
  not_found: true,
  withheld: true,
  own_workload: true,
  target_replaced: true,
  target_changed: true,
  write_unverified: true,
  failed: true,
};

describe("指令失败类别的说明", () => {
  for (const [lang, ui] of [["zh", uiZh], ["ja", uiJa]] as const) {
    it(`${lang}：每个类别都有`, () => {
      const texts = ui.audit.failCodes as Record<string, string>;
      for (const code of Object.keys(CODES)) expect(texts[code], code).toBeTruthy();
    });
  }
});
