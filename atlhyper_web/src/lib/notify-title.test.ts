import { describe, expect, it } from "vitest";
import type { NotifyDelivery } from "@/types/notify";
import { deliveryKindText, deliveryTitleText } from "./notify-title";
import { zhNotifications } from "@/i18n/locales/notify-zh";
import { jaNotifications } from "@/i18n/locales/notify-ja";
import { uiZh } from "@/i18n/locales/ui-zh";
import { uiJa } from "@/i18n/locales/ui-ja";
import { uiEn } from "@/i18n/locales/ui-en";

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
  it("知道出了什么事：与事件列表同一句，对象带命名空间；恢复的说当时；全集群的错误日志写全集群", () => {
    const what = { kind: "slow", signal: "apm_latency", reason: "", host: "", number: { unit: "ms", now: 1240, usual: 230, bound: "most", since: null, times: 0 }, operation: null, onlyOperation: false, replicas: null, services: [], behind: null, memory: null, machines: null, condition: null, days: 0, at: "2026-03-02T09:00:00Z" } as NonNullable<NotifyDelivery["what"]>;
    const extras = { what: { copy: uiZh.what, reasons: {} as never, signals: { apm_latency: "链路延迟升高" } } };
    const said = (w: NonNullable<NotifyDelivery["what"]>, kind: NotifyDelivery["kind"], type = "service", target = "shop/checkout") => deliveryTitleText({ alertTitle: "x", title: { code: "incident_problem", params: { type, target, signal: "apm_latency", cause: "" } }, what: w, kind }, uiZh.notify.titles, {}, extras);
    expect(said(what, "firing")).toBe("shop/checkout 变慢：P95 1.24 秒，平时最多 230 毫秒");
    expect(said({ ...what, number: { ...what.number!, now: null } }, "resolved")).toBe("shop/checkout 变慢：链路延迟升高，平时最多 230 毫秒");
    expect(said({ ...what, kind: "unreachable", host: "shop.example.com", number: null }, "firing", "ingress", "shop/web")).toContain("shop.example.com 从外面打不开");
    expect(said({ ...what, kind: "error_logs", number: { ...what.number!, unit: "per_5m", now: 726, usual: 10, times: 73 } }, "firing", "logs", "global")).toContain(uiZh.what.wholeCluster);
  });
  it("被同一处拖坏的几个服务：写那一处在出错还是变慢、连累几个；说不准的两样都写", () => {
    const extras = { dependency: uiZh.notify.dependency, dependencyOn: uiZh.notify.dependencyOn };
    const said = (how: string) => deliveryTitleText({ alertTitle: "x", title: { code: "cogroup_dependency", params: { count: "3", targets: "a, b, c", shared: "database", sharedName: "mysql:orders", how } } }, uiZh.notify.titles, {}, extras);
    expect(said("failing")).toBe("数据库 mysql:orders 出错，连累 3 个服务（a, b, c）");
    expect(said("slow")).toBe("数据库 mysql:orders 变慢，连累 3 个服务（a, b, c）");
    expect(said("")).toBe("数据库 mysql:orders 变慢或出错，连累 3 个服务（a, b, c）");
  });
  it("旧记录或不认识的代码：照原文", () => {
    expect(deliveryTitleText({ alertTitle: "Agent 离线", title: null }, titles)).toBe("Agent 离线");
    expect(deliveryTitleText({ alertTitle: "x", title: { code: "k8s_event", params: {} } }, titles)).toBe("x");
  });
});

describe("deliveryTitleText · 什么问题与方案", () => {
  const t = { incident_problem: "{type} {target} {problem}", incident_condition: "{type} {target} 告警条件「{condition}」过线", incident_risk: "{type} {target} 风险异常" };
  const params = { type: { deployment: "Deployment" } };
  const extras = {
    problem: (signal: string, cause: string) => (signal === "container_crash" ? "容器异常" : signal) + (cause ? `（${cause === "OOMKilled" ? "内存超限被终止" : cause}）` : ""),
    planSuffix: " · 方案（{change} · {target}）",
    planChanges: { scale_replicas: "调副本数" },
  };
  it("系统发现的：主证据写成话", () => {
    const d = { alertTitle: "x", title: { code: "incident_problem" as const, params: { type: "deployment", target: "shop/api", signal: "container_crash", cause: "OOMKilled" } } };
    expect(deliveryTitleText(d, t, params, extras)).toBe("Deployment shop/api 容器异常（内存超限被终止）");
  });
  it("同一组副本先后出同样的事：几个 Pod、什么问题（与系统发现的同一套叫法）", () => {
    const tr = { cogroup_replicas: "{count} 个 Pod 先后出同样的问题：{problem}（{targets}）" };
    const d = { alertTitle: "x", title: { code: "cogroup_replicas" as const, params: { count: "3", targets: "shop/cache-0, shop/cache-1", signal: "container_crash", cause: "OOMKilled" } } };
    expect(deliveryTitleText(d, tr, params, extras)).toBe("3 个 Pod 先后出同样的问题：容器异常（内存超限被终止）（shop/cache-0, shop/cache-1）");
  });
  it("节点出的是集群底层的事：写哪台节点、什么问题、几起", () => {
    const d = { alertTitle: "x", title: { code: "cogroup_platform" as const, params: { count: "19", targets: "节点 node-a, a.example.com …", node: "node-a", signal: "disk_slow", cause: "write_stalled" } } };
    const problem = (signal: string, cause: string) => `${signal}/${cause}`;
    expect(deliveryTitleText(d, uiZh.notify.titles, {}, { problem })).toBe("节点 node-a disk_slow/write_stalled，连同它一共 19 个对象出了问题（节点 node-a, a.example.com …）");
  });

  it("节点不就绪或重启时出的事：哪台节点、几起（语言文件里的那一句，中日文）", () => {
    const d = { alertTitle: "x", title: { code: "cogroup_node" as const, params: { count: "39", targets: "节点 node-a, ns-01/app-01 …", node: "node-a" } } };
    expect(deliveryTitleText(d, uiZh.notify.titles, params, extras)).toBe("节点 node-a 不就绪或重启过，连同它一共 39 个对象出了问题（节点 node-a, ns-01/app-01 …）");
    expect(deliveryTitleText(d, uiJa.notify.titles, params, extras)).toContain("ノード node-a");
  });
  it("一组里的对象带类型时按界面语言写；域名原样，没列完的末尾写 …", () => {
    const d = { alertTitle: "x", title: { code: "cogroup_node" as const, params: { count: "39", targets: "节点 node-a, 服务 shop/api …", objects: "node|node-a,service|shop/api,|shop.example.com", node: "node-a" } } };
    expect(deliveryTitleText(d, uiEn.notify.titles, { type: uiEn.incidents.subjectType }, extras)).toBe("Node node-a: not ready or rebooted; 39 objects in trouble, the node included (Node node-a, Service shop/api, shop.example.com …)");
  });
  it("告警条件的：写条件名", () => {
    const d = { alertTitle: "x", title: { code: "incident_condition" as const, params: { type: "deployment", target: "shop/api", condition: "示例条件" } } };
    expect(deliveryTitleText(d, t, params, extras)).toBe("Deployment shop/api 告警条件「示例条件」过线");
  });
  it("方案的说明：带上改动类型与对象，同一起事件的几份分得开", () => {
    const base = { type: "deployment", target: "shop/api" };
    const a = { alertTitle: "x", title: { code: "incident_risk" as const, params: { ...base, planChange: "scale_replicas", planTarget: "shop/api" } } };
    const b = { alertTitle: "x", title: { code: "incident_risk" as const, params: { ...base, planChange: "set_resources", planTarget: "shop/api" } } };
    expect(deliveryTitleText(a, t, params, extras)).toBe("Deployment shop/api 风险异常 · 方案（调副本数 · shop/api）");
    expect(deliveryTitleText(b, t, params, extras)).not.toBe(deliveryTitleText(a, t, params, extras));
  });
});

// 送达记录的种类：「反复出现」带上第几次（独立字段，⛔ 不从消息文字里解析）；旧记录没有这个数时只写种类
describe("deliveryKindText", () => {
  it("反复出现 · 第 N 次（中日文）", () => {
    expect(deliveryKindText({ kind: "reoccurring", reoccurrences: 3 }, zhNotifications.kind, uiZh.notify.kindNth)).toBe("反复出现 · 第 3 次");
    expect(deliveryKindText({ kind: "reoccurring", reoccurrences: 3 }, jaNotifications.kind, uiJa.notify.kindNth)).toBe("再発の繰り返し · 3 回目");
  });
  it("没有次数（旧记录）或别的种类：只写种类", () => {
    expect(deliveryKindText({ kind: "reoccurring", reoccurrences: null }, zhNotifications.kind, uiZh.notify.kindNth)).toBe("反复出现");
    expect(deliveryKindText({ kind: "firing", reoccurrences: null }, zhNotifications.kind, uiZh.notify.kindNth)).toBe("触发");
  });
});

describe("deliveryTitleText · 同一时刻一起出问题的一组", () => {
  it("组合成的那一条：几个、前几个对象，中日文", () => {
    const d = { alertTitle: "x", title: { code: "cogroup_probe_unreachable" as const, params: { count: "16", targets: "a.example.com, b.example.com …" } } };
    expect(deliveryTitleText(d, uiZh.notify.titles)).toBe("16 个入口同时从外面打不开（a.example.com, b.example.com …）");
    expect(deliveryTitleText(d, uiJa.notify.titles)).toBe("16 件の入口が同時に外部から開けない（a.example.com, b.example.com …）");
  });
});
