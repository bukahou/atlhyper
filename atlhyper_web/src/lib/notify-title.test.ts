import { describe, expect, it } from "vitest";
import { deliveryTitleText } from "./notify-title";

const titles = { probe_unreachable: "{host} 从外面打不开" };

describe("deliveryTitleText", () => {
  it("有代码：按语言文件写", () => {
    expect(deliveryTitleText({ alertTitle: "从外面打不开", title: { code: "probe_unreachable", params: { host: "shop.example.com" } } }, titles)).toBe("shop.example.com 从外面打不开");
  });
  it("参数里的类型与 K8s 事件原因写成话，没列到的原样", () => {
    const t = { incident_risk: "{type} {target} 风险异常", k8s_event: "{kind} {resource} {reason}" };
    const params = { type: { deployment: "Deployment", service: "服务" }, reason: { BackOff: "等待重启（退避）" } };
    expect(deliveryTitleText({ alertTitle: "x", title: { code: "incident_risk", params: { type: "service", target: "shop/checkout" } } }, t, params)).toBe("服务 shop/checkout 风险异常");
    expect(deliveryTitleText({ alertTitle: "x", title: { code: "k8s_event", params: { kind: "Pod", resource: "shop/api-1", reason: "BackOff" } } }, t, params)).toBe("Pod shop/api-1 等待重启（退避）");
    expect(deliveryTitleText({ alertTitle: "x", title: { code: "k8s_event", params: { kind: "Pod", resource: "shop/api-1", reason: "New" } } }, t, params)).toBe("Pod shop/api-1 New");
  });
  it("旧记录或不认识的代码：照原文", () => {
    expect(deliveryTitleText({ alertTitle: "Agent 离线", title: null }, titles)).toBe("Agent 离线");
    expect(deliveryTitleText({ alertTitle: "x", title: { code: "k8s_event", params: {} } }, titles)).toBe("x");
  });
});
