import { describe, expect, it } from "vitest";
import { askJa } from "./ui-ask-ja";
import { askZh } from "./ui-ask-zh";

// 新建调查页的建议问题按原型六个（风险、过去 24 小时、最慢的服务、最吃紧的节点、错误预算、重启），中日文一一对应
describe("新建调查的建议问题", () => {
  it("六个，中日文图标顺序一致", () => {
    expect(askZh.suggestions.map((x) => x.icon)).toEqual(["alert", "clock", "svc", "server", "gauge", "logs"]);
    expect(askJa.suggestions.map((x) => x.icon)).toEqual(askZh.suggestions.map((x) => x.icon));
  });
});
