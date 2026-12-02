import { describe, expect, it } from "vitest";
import { deliveryTitleText } from "./notify-title";

const titles = { probe_unreachable: "{host} 从外面打不开" };

describe("deliveryTitleText", () => {
  it("有代码：按语言文件写", () => {
    expect(deliveryTitleText({ alertTitle: "从外面打不开", title: { code: "probe_unreachable", params: { host: "shop.example.com" } } }, titles)).toBe("shop.example.com 从外面打不开");
  });
  it("旧记录或不认识的代码：照原文", () => {
    expect(deliveryTitleText({ alertTitle: "Agent 离线", title: null }, titles)).toBe("Agent 离线");
    expect(deliveryTitleText({ alertTitle: "x", title: { code: "k8s_event", params: {} } }, titles)).toBe("x");
  });
});
