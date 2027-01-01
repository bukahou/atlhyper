import { describe, expect, it } from "vitest";
import type { Incident } from "@/api/aiops";
import type { PlannedRepeat } from "@/api/incident-list";
import { incidentListZh } from "@/i18n/locales/ui-incident-list-zh";
import { zh } from "@/i18n/locales/zh";
import { reasonTextsOf } from "@/ui/incidents/reason-texts";
import { causeText, foldMembers, plannedRow, repeatText, rowText, whenText } from "./list-row";
import type { IncidentWhat } from "./what";

const texts = { copy: zh.ui.what, reasons: reasonTextsOf(zh), signals: zh.aiops.detail.signalName as Record<string, string> };
const copy = zh.ui.incidentList;
const u = zh.ui.incidents.duration;
const what = (kind: string, over: Partial<IncidentWhat> = {}) => ({ kind, signal: "", reason: "", host: "", number: null, operation: null, replicas: null, services: [], behind: null, memory: null, condition: null, days: 0, at: "", ...over }) as IncidentWhat;
const incident = (over: Partial<Incident>) => ({ id: "inc-1", subject: "shop/service/checkout", subjectType: "service", subjectName: "checkout", startedAt: "2026-01-08T03:00:00Z", impacted: [], coGroup: null, what: null, ...over }) as Incident;
const folded = (id: string, name: string, afterSeconds: number, over: object = {}) => ({ incidentId: id, subject: `shop/service/${name}`, subjectType: "service", subjectNamespace: "shop", subjectName: name, state: "stable", severity: "high", startedAt: "", what: null, afterSeconds, source: false, ...over }) as NonNullable<Incident["folded"]>[number];
const member = (id: string, name: string, startedAt: string, w: IncidentWhat | null = null) => ({ incidentId: id, subject: `shop/service/${name}`, subjectType: "service", subjectName: name, state: "stable", severity: "high", startedAt, what: w });

describe("事件列表的一行", () => {
  it("好几个网址一起打不开的合成一行，写几个；点开列出每一个", () => {
    const down = (host: string) => what("unreachable", { host });
    const x = incident({
      what: down("a.example.com"),
      coGroup: { id: "inc-1", representative: true, size: 3, kind: "simultaneous", release: null, windowSeconds: 120, members: [member("inc-1", "a", "2026-01-08T03:00:00Z", down("a.example.com")), member("inc-3", "c", "2026-01-08T03:00:30Z", down("c.example.com")), member("inc-2", "b", "2026-01-08T03:00:00Z", down("b.example.com"))] } as Incident["coGroup"],
    });
    expect(rowText(x, false, texts).title).toBe("3 个网址从外面打不开");
    const rows = [folded("inc-1", "a", 0, { what: down("a.example.com") }), folded("inc-2", "b", 0, { what: down("b.example.com") }), folded("inc-3", "c", 30, { what: down("c.example.com") })];
    expect(foldMembers({ id: "inc-1", folded: rows }, texts, copy, u).map((m) => [m.who, m.when])).toEqual([["a.example.com", ""], ["b.example.com", "同一刻"], ["c.example.com", "晚 30 秒"]]);
  });
  it("没有网址的带上命名空间：两个命名空间里同名的分得开", () => {
    const at = (id: string, ns: string) => folded(id, "web", 0, { subject: `${ns}/ingress/web`, subjectNamespace: ns, subjectType: "ingress", what: what("unreachable") });
    expect(foldMembers({ id: "inc-1", folded: [folded("inc-1", "checkout", 0), at("inc-2", "shop"), at("inc-3", "shop-staging")] }, texts, copy, u).slice(1).map((r) => r.who)).toEqual(["shop/web", "shop-staging/web"]);
  });
  it("牵连的写名字，最多三个；源头排第一", () => {
    const x = incident({ what: what("no_requests"), impacted: ["a", "b", "c", "d"].map((n, i) => member(`i-${n}`, n, `2026-01-08T03:0${i + 1}:00Z`)) as Incident["impacted"] });
    expect(rowText(x, false, texts).notes).toContain("牵连 a、b、c 等 4 个");
    expect(foldMembers({ id: "inc-1", folded: [folded("inc-1", "checkout", 0, { source: true }), folded("i-a", "a", 60)] }, texts, copy, u).map((m) => [m.who, m.when])).toEqual([["shop/checkout", "源头"], ["shop/a", "晚 1 分钟"]]);
    expect(foldMembers({ id: "inc-1" }, texts, copy, u)).toEqual([]);
  });
  it("同一次发布带出的写是一次发布，断成什么样", () => {
    const x = incident({ what: what("container", { signal: "container_crash", reason: "ImagePullBackOff" }), coGroup: { id: "inc-1", representative: true, size: 7, kind: "release", release: { app: "shop", revision: "abc1234", origin: "argocd" }, windowSeconds: 600, members: [] } as unknown as Incident["coGroup"] });
    expect(rowText(x, false, texts).title).toBe("一次发布有 7 个对象出了问题：容器拉不到镜像");
  });
  it("一个原因弄坏一片的：写几个一起坏、共同的那一处；代表好了、里面还有没好的写还剩谁", () => {
    const group = (over: object) => ({ id: "inc-1", representative: true, size: 21, ongoing: 21, windowSeconds: 120, release: null, shared: null, members: [], ...over }) as unknown as Incident["coGroup"];
    const together = incident({ what: what("no_pods"), coGroup: group({ kind: "together" }) });
    expect(rowText(together, true, texts)).toEqual({ title: "21 个应用同一分钟一起坏了", notes: ["多半是同一个原因，源头还不知道"] });
    const unlike = incident({ what: what("no_pods"), coGroup: group({ kind: "together", apps: 4, alike: false }) });
    expect(rowText(unlike, true, texts)).toEqual({ title: "4 个应用同一分钟一起坏了", notes: ["毛病不一样，可能是同一个原因，也可能是碰巧"] });
    const shared = incident({ what: what("no_pods"), coGroup: group({ kind: "together", shared: { kind: "node", namespace: "", name: "node-1", source: false } }) });
    expect(rowText(shared, true, texts).notes).toEqual(["多半是同一个原因，源头还不知道；它们都在节点 node-1 上"]);
    const tunnel = { kind: "deployment", namespace: "edge", name: "tunnel", source: true };
    expect(rowText(incident({ what: what("no_pods"), coGroup: group({ kind: "entry", shared: tunnel }) }), true, texts).title).toBe("edge/tunnel 断了，经过它的入口从外面打不开，一共 21 个对象");
    const left = group({ kind: "together", ongoing: 1, members: [{ ...member("i-a", "a", "2026-01-08T03:01:00Z"), state: "recovery" }, { ...member("i-b", "b", "2026-01-08T03:01:00Z"), state: "incident" }] });
    expect(rowText(incident({ what: what("no_pods"), coGroup: left }), false, texts).notes).toContain("还有 1 个没好：b");
    expect(rowText(incident({ what: what("no_pods"), coGroup: left }), true, texts).notes).not.toContain("还有 1 个没好：b");
  });
  it("多出来的时间都花在一个数据库上的，写是哪一个", () => {
    const blamed = { kind: "database", name: "mysql:orders", failing: false } as Incident["blamed"];
    expect(rowText(incident({ what: what("slow"), blamed }), true, texts).notes).toContain("多出来的时间大半花在数据库 mysql:orders 上");
    expect(rowText(incident({ what: what("failing"), blamed: { ...blamed!, kind: "external", name: "pay.example.net", failing: true } }), true, texts).notes).toContain("失败大半出在集群外面的 pay.example.net 上");
    expect(rowText(incident({ what: what("slow"), blamed: { ...blamed!, name: "redis", address: "cache.shop" } }), true, texts).notes).toContain("多出来的时间大半花在数据库 redis@cache.shop 上");
    expect(rowText(incident({ what: what("slow"), blamed: { ...blamed!, kind: "external", name: "" } }), true, texts).notes).toContain("多出来的时间大半花在集群外面的一个地址上");
  });
  it("为什么：没查清先写最可能的、再写还差什么；只有初步看法的写初步看法；没有权限只写查到哪一步；计划内的不写没查", () => {
    const unclear = { cause: { state: "unclear", statement: "可能是数据库", gap: "数据库的指标" } } as Pick<Incident, "cause">;
    expect(causeText(unclear, false, false, copy)).toEqual({ text: "最可能：可能是数据库", gap: "还差：数据库的指标", dim: true });
    expect(causeText({ cause: { state: "unclear", statement: "", gap: "数据库的指标" } } as Pick<Incident, "cause">, false, false, copy).text).toBe("没查清，还差：数据库的指标");
    expect(causeText({ cause: { state: "quick", statement: "多半是内存漏了", gap: "" } } as Pick<Incident, "cause">, false, false, copy)).toEqual({ text: "初步看法：多半是内存漏了", gap: "", dim: true });
    expect(causeText({ cause: { state: "quick", statement: "", gap: "" } } as Pick<Incident, "cause">, false, false, copy).text).toBe("快速看过一眼");
    expect(causeText({ cause: { state: "quick_unclear", statement: "", gap: "" } } as Pick<Incident, "cause">, false, false, copy)).toEqual({ text: "快速看过，还看不出原因", gap: "", dim: true });
    expect(causeText({ cause: { state: "quick", statement: "", gap: "" } } as Pick<Incident, "cause">, true, false, copy).text).toBe("只快速看过一眼");
    expect(causeText(unclear, true, false, copy).text).toBe("没查清");
    expect(causeText({ cause: { state: "none", statement: "", gap: "" } } as Pick<Incident, "cause">, false, true, copy).text).toBe("事先就知道会断，不通知、不调查");
    expect(causeText({ cause: { state: "partial", statement: "数据库慢了", gap: "谁在查" } } as Pick<Incident, "cause">, false, false, copy)).toEqual({ text: "数据库慢了", gap: "还差：谁在查", dim: false });
  });
  it("计划内的收成一行：每次都断的写每次，只断过一次的不写每次", () => {
    const p = { expected: { kind: "rollout", label: "cart", labelHidden: false, windowId: null, until: "", overdueAt: null }, incidentId: "i", times: 28, objects: 1, ongoing: 0, lastAt: "2026-01-08T03:00:00Z", typicalSeconds: 30 } as PlannedRepeat;
    expect(plannedRow(p, 30, copy, u, () => "01-08 12:00")).toEqual({ when: "30 天 28 次", title: "cart 每次发布都会断 30 秒左右", note: "最近一次 01-08 12:00", lasted: "每次约 30 秒" });
    expect(plannedRow({ ...p, times: 1 }, 30, copy, u, () => "").title).toBe("cart 发布时断过");
  });
  it("今天的写今天", () => {
    const now = new Date(2026, 0, 8, 12, 0);
    expect(whenText(new Date(2026, 0, 8, 9, 5).toISOString(), now, copy)).toBe("今天 09:05");
    expect(whenText(new Date(2026, 0, 7, 9, 5).toISOString(), now, copy)).toBe("01-07 09:05");
  });
});

describe("反复出现的那一行", () => {
  const when = () => "12-20 14:00";
  it("写几天里几次、上一起是什么时候；都在同一件里时说清", () => {
    expect(repeatText({ times: 23, previousAt: "2026-12-20T05:00:00Z" }, 30, incidentListZh, when)).toBe("30 天里 23 次，上一起 12-20 14:00");
    expect(repeatText({ times: 3, previousAt: null }, 30, incidentListZh, when)).toBe("30 天里 3 次，都在这一件里");
    expect(repeatText(undefined, 30, incidentListZh, when)).toBe("");
  });
});
