import { describe, expect, it } from "vitest";
import type { SearchHit } from "@/api/search";
import { defaultHit, defaultPage, hitHref, hitSubtitle, type SearchCopy } from "./search-hits";

const copy: SearchCopy = { service: "服务 · {namespace}", pod: "Pod · {namespace} · {status}", node: "节点", nodeNotReady: "节点 · 没有就绪", workload: "{kind} · {namespace}", ingress: "入口域名", middleware: "{kind} · {namespace}", incident: "事件 · {state}", incidentPlanned: "事件 · {state} · 计划内", error: "错误 · {service} · {operation}", errorCall: "错误 · {service} · 调用别人（路径登录后可见）" };
const hit = (h: Partial<SearchHit>): SearchHit => ({ kind: "pod", entity: { resourceKind: "", namespace: "", name: "", id: "" }, label: "", subtitle: { code: "pod", params: {} }, tone: "", ...h });
const label = {
  state: (s: string) => (s === "incident" ? "进行中" : s),
  kind: (k: string) => (k === "statefulset" ? "StatefulSet" : k),
  podStatus: (reason: string, phase: string) => (reason === "CrashLoopBackOff" ? "反复被终止" : phase === "Running" ? "运行中" : phase),
};

describe("search-hits", () => {
  it("按种类生成地址", () => {
    expect(hitHref(hit({ kind: "workload", entity: { resourceKind: "statefulset", namespace: "data", name: "db", id: "" } }))).toContain("/infra/resources/statefulset?open=data%2Fdb");
    expect(hitHref(hit({ kind: "middleware", entity: { resourceKind: "", namespace: "shop", name: "cache", id: "redis/shop/cache" } }))).toBe("/middleware/redis/shop/cache");
    expect(hitHref(hit({ kind: "incident", entity: { resourceKind: "", namespace: "", name: "", id: "inc-1" } }))).toContain("/incidents/inc-1");
    expect(hitHref(hit({ kind: "error", entity: { resourceKind: "", namespace: "shop", name: "checkout", id: "0123456789abcdef" } }))).toContain("/errors/0123456789abcdef");
    expect(hitHref(hit({ kind: "ingress", entity: { resourceKind: "", namespace: "", name: "shop.example.com", id: "" } }))).toContain("/slo?host=shop.example.com");
  });
  it("第二行", () => {
    expect(hitSubtitle(hit({ subtitle: { code: "node", params: { ready: "false" } } }), copy, label)).toBe("节点 · 没有就绪");
    expect(hitSubtitle(hit({ kind: "error", subtitle: { code: "errorCall", params: { service: "gateway" } } }), copy, label)).toBe("错误 · gateway · 调用别人（路径登录后可见）");
    expect(hitSubtitle(hit({ subtitle: { code: "workload", params: { kind: "statefulset", namespace: "data" } } }), copy, label)).toBe("StatefulSet · data");
    expect(hitSubtitle(hit({ subtitle: { code: "incident", params: { state: "incident", id: "inc-1" } } }), copy, label)).toBe("事件 · 进行中");
    // 计划内的中断：后端给 expected = true 时才写
    expect(hitSubtitle(hit({ subtitle: { code: "incident", params: { state: "incident", id: "inc-1", expected: "true" } } }), copy, label)).toBe("事件 · 进行中 · 计划内");
    expect(hitSubtitle(hit({ subtitle: { code: "incident", params: { state: "incident", id: "inc-1", expected: "false" } } }), copy, label)).toBe("事件 · 进行中");
    // Pod：有故障原因写原因，否则写阶段（不显示 K8s 原文）
    expect(hitSubtitle(hit({ subtitle: { code: "pod", params: { namespace: "shop", phase: "Running", reason: "CrashLoopBackOff" } } }), copy, label)).toBe("Pod · shop · 反复被终止");
    expect(hitSubtitle(hit({ subtitle: { code: "pod", params: { namespace: "shop", phase: "Running", reason: "" } } }), copy, label)).toBe("Pod · shop · 运行中");
  });
});

describe("输入名字后默认选中哪一个", () => {
  const obj = (kind: SearchHit["kind"], name: string, label = name, id = ""): SearchHit => hit({ kind, label, entity: { resourceKind: kind === "workload" ? "deployment" : "", namespace: "shop", name, id } });
  const svc = obj("service", "checkout");
  const web = obj("service", "checkout-web");
  const pod = obj("pod", "checkout-7d9f-x2");
  const inc = obj("incident", "checkout", "checkout", "inc-1");

  it("和名字完全相同：选它，不分大小写、不管前后空白；排在后面也选它", () => {
    expect(defaultHit(" Checkout ", [web, pod, svc])).toBe(svc);
  });
  it("是名字的开头：选第一个对上的", () => {
    expect(defaultHit("check", [web, svc])).toBe(web);
    expect(defaultHit("checkout-7", [svc, pod])).toBe(pod);
  });
  it("一句话里带着名字：是在提问，不选对象", () => {
    expect(defaultHit("checkout 为什么变慢", [svc])).toBeNull();
    expect(defaultHit("为什么 checkout 慢", [svc])).toBeNull();
  });
  it("名字中间对上的不算；没有结果、没输入时照旧", () => {
    expect(defaultHit("out", [svc])).toBeNull();
    expect(defaultHit("checkout", [])).toBeNull();
    expect(defaultHit("  ", [svc])).toBeNull();
  });
  it("事件、错误不按名字选（名字是它的主体的），输入编号时才选", () => {
    expect(defaultHit("checkout", [inc])).toBeNull();
    expect(defaultHit("checkout", [inc, svc])).toBe(svc);
    expect(defaultHit("inc-1", [svc, inc])).toBe(inc);
  });
});

describe("defaultPage：输入的正好是页面的名字", () => {
  const pages = [
    { key: "logs", names: ["日志"] },
    { key: "slo", names: ["SLO"] },
    { key: "settings", names: ["设置"] },
    { key: "settings-audit", names: ["设置 · 审计", "审计"] },
  ];

  it("完全相同才算：前后的空白与大小写不管", () => {
    expect(defaultPage(" 日志 ", pages)).toBe("logs");
    expect(defaultPage("slo", pages)).toBe("slo");
    expect(defaultPage("设置", pages)).toBe("settings");
    expect(defaultPage("审计", pages)).toBe("settings-audit");
  });

  it("只有一部分相同、或一句话里带着它：不选页面", () => {
    for (const q of ["", "日", "日志为什么变多了"]) expect(defaultPage(q, pages)).toBeNull();
  });
});
