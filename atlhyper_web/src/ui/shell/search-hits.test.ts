import { describe, expect, it } from "vitest";
import type { SearchHit } from "@/api/search";
import { hitHref, hitSubtitle, type SearchCopy } from "./search-hits";

const copy: SearchCopy = { service: "服务 · {namespace}", pod: "Pod · {namespace} · {status}", node: "节点", nodeNotReady: "节点 · 没有就绪", workload: "{kind} · {namespace}", ingress: "入口域名", incident: "事件 · {state}", incidentPlanned: "事件 · {state} · 计划内", error: "错误 · {service} · {operation}", errorCall: "错误 · {service} · 调用别人（路径登录后可见）" };
const hit = (h: Partial<SearchHit>): SearchHit => ({ kind: "pod", entity: { resourceKind: "", namespace: "", name: "", id: "" }, label: "", subtitle: { code: "pod", params: {} }, tone: "", ...h });
const label = {
  state: (s: string) => (s === "incident" ? "进行中" : s),
  kind: (k: string) => (k === "statefulset" ? "StatefulSet" : k),
  podStatus: (reason: string, phase: string) => (reason === "CrashLoopBackOff" ? "反复被终止" : phase === "Running" ? "运行中" : phase),
};

describe("search-hits", () => {
  it("按种类生成地址", () => {
    expect(hitHref(hit({ kind: "workload", entity: { resourceKind: "statefulset", namespace: "data", name: "db", id: "" } }))).toContain("/infra/resources/statefulset?open=data%2Fdb");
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
