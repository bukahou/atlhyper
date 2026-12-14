import { describe, expect, it } from "vitest";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { listImpactedFoldText } from "./linked";

describe("listImpactedFoldText", () => {
  it("源头一行下面：受影响 N 起（N 是后端给的 linkedCount，不按展开的条数数）", () => {
    expect(listImpactedFoldText({ linkedCount: 3 }, incidentsZh.linked.fold)).toBe("受影响 3 起");
    expect(listImpactedFoldText({ linkedCount: 3 }, incidentsJa.linked.fold)).toBe("影響を受けた 3 件");
  });
  it("没有归到它下面的（组员、或没有关联）：空串，不出这一行", () => {
    expect(listImpactedFoldText({ linkedCount: 0 }, incidentsZh.linked.fold)).toBe("");
  });
});
