import { describe, expect, it } from "vitest";
import { askEn } from "./ui-ask-en";
import { askJa } from "./ui-ask-ja";
import { askZh } from "./ui-ask-zh";
import { sloZh } from "./ui-slo-zh";

// 新建调查页哪天都能问的几个（风险、还能错多少、重启）；其余几个与总览同一套，三种语言都要有它们的副标题
describe("新建调查的建议问题", () => {
  it("三个，各语言图标顺序一致", () => {
    expect(askZh.suggestions.map((x) => x.icon)).toEqual(["alert", "gauge", "logs"]);
    for (const other of [askJa, askEn]) {
      expect(other.suggestions.map((x) => x.icon)).toEqual(askZh.suggestions.map((x) => x.icon));
      expect(Object.keys(other.suggestionSubs)).toEqual(Object.keys(askZh.suggestionSubs));
    }
  });

  it("问的是 SLO 页上看得到的叫法", () => {
    expect(askZh.suggestions[1].q).toContain(sloZh.table.left);
  });
});
