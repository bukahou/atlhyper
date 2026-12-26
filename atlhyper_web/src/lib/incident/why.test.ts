import { describe, expect, it } from "vitest";
import type { IncidentChain, IncidentDetail, IncidentInvestigation } from "@/api/aiops";
import { zh } from "@/i18n/locales/zh";
import { factsOf, momentsWithSpan, ownSpan } from "./facts";
import { marksOnAxis, rowLines, type SpreadRow } from "./spread";
import { basisOf, whyOf } from "./why";

const g = zh.ui.glance;
type Inv = Pick<IncidentInvestigation, "findings" | "conclusion" | "structured">;
const cause = (statement: string, clear: boolean) => ({ statement, clear, confidence: clear ? 0.9 : 0.3, entityKey: "" });
const inv = (direct: ReturnType<typeof cause>, root: ReturnType<typeof cause>, gap = ""): Inv => ({
  structured: true, conclusion: "found", findings: { summary: "", causes: { direct, root, gap }, rootCause: { statement: "" }, confirmed: [{ statement: "a", basis: "", entityKey: "shop/service/web" }, { statement: "b", basis: "" }], ruledOut: [], open: [{ statement: gap, basis: "" }, { statement: "c", basis: "" }], confidence: 0.5 },
});

describe("为什么", () => {
  it("大字写直接原因，下面写再往前；没查清的写可能", () => {
    expect(whyOf(inv(cause("接口一调就崩", true), cause("昨天的提交带上来的", true)), g.why)).toEqual({ lead: "接口一调就崩", further: "再往前：昨天的提交带上来的" });
    expect(whyOf(inv(cause("隧道断了", true), cause("路由器定时重启", false)), g.why).further).toBe("再往前（没证实）：路由器定时重启");
    expect(whyOf(inv(cause("数据库慢", false), cause("", false)), g.why)).toEqual({ lead: "最可能：数据库慢", further: "" });
    expect(whyOf(inv(cause("", false), cause("", false)), g.why).lead).toBe(g.why.unknown);
  });
  it("两样说的是同一句就只说一遍", () => {
    expect(whyOf(inv(cause("内存漏了", true), cause("内存漏了", true)), g.why).further).toBe("");
  });
  it("依据带上说的是哪一处；还差什么排在不确定的第一条，不重复", () => {
    const chain = { lanes: [{ key: "lane-web", entity: { key: "shop/service/web" }, metric: { key: "service.p95", unit: "ms" } }] } as unknown as IncidentChain;
    const b = basisOf(inv(cause("x", true), cause("", false), "数据库的指标").findings, chain);
    expect(b.known.map((k) => k.lane)).toEqual(["lane-web", ""]);
    expect(b.open.map((p) => p.statement)).toEqual(["数据库的指标", "c"]);
  });
});

const row = (over: Partial<SpreadRow>): SpreadRow => ({ lane: "l", name: "web", type: "service", role: "source", shape: "band", metric: null, values: [], peak: null, usual: null, from: "2026-01-08T03:00:00Z", to: "2026-01-08T03:06:00Z", bad: [], lateSeconds: null, replicas: null, failures: 0, peakErrorPct: null, incidentId: "", ...over });
const texts = { copy: g.spread, metrics: zh.ui.incidents.chain.metric as Record<string, string>, types: zh.ui.incidents.subjectType, units: zh.ui.services.units, delay: zh.ui.incidents.chain.delay };
const now = new Date("2026-01-08T04:00:00Z");
const at = (iso: string) => { const d = new Date(iso); return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`; };

describe("怎么传开的一行", () => {
  it("画的是坏掉的那个数：源头写平时，跟着坏的写晚多久", () => {
    const curve = { shape: "curve" as const, metric: { key: "service.error_rate" as const, unit: "percent" as const }, peak: 40, usual: 0.12 };
    expect(rowLines(row(curve), now, texts)).toMatchObject({ value: "最高 40%", note: "平时 0.12%" });
    expect(rowLines(row({ ...curve, role: "dragged", lateSeconds: 60 }), now, texts).note).toBe("晚 1 分钟");
  });
  it("副本断了的写还剩几个与从几点到几点，不写内存", () => {
    expect(rowLines(row({ replicas: { desired: 2, down: 2 } }), now, texts)).toEqual({ sub: "能用的副本 · 共 2 个", value: "0 / 2", note: `${at("2026-01-08T03:00:00Z")} – ${at("2026-01-08T03:06:00Z")}` });
    expect(rowLines(row({ type: "external", failures: 4, to: null }), now, texts)).toMatchObject({ sub: "从外面打不开 4 次", value: `${at("2026-01-08T03:00:00Z")} 起，还没好` });
  });
  it("时间轴之外的时刻不画在图上", () => {
    const chain = { window: { from: "2026-01-08T02:52:00Z", to: "2026-01-08T03:20:00Z", stepSeconds: 60 }, spread: { marks: [{ kind: "release", at: "2026-01-08T01:00:00Z", name: "web" }, { kind: "found", at: "2026-01-08T03:03:00Z", name: "" }] } } as unknown as IncidentChain;
    expect(marksOnAxis(chain, g.spread.marks).map((m) => m.text)).toEqual([`${at("2026-01-08T03:03:00Z")} 发现`]);
  });
});

describe("标题下面那一行与各处说的是同一段", () => {
  const x = { startedAt: "2026-01-08T03:00:00Z", activeSeconds: 1140, episodes: 1, state: "stable", clearing: null, endUnknown: false, impacted: [], impacts: ["a", "b", "c", "d"].map((name) => ({ name })) } as unknown as IncidentDetail;
  const chain = { spread: { rows: [row({ from: "2026-01-08T03:01:00Z", to: "2026-01-08T03:11:00Z" })] } } as unknown as IncidentChain;
  const copy = { copy: g.facts, duration: zh.ui.incidents.duration, endUnknown: "" };
  it("用真的坏着的那一段；取到之前不先写结束", () => {
    expect(factsOf(x, chain, false, now, copy).times[1]).toBe("坏了 10 分钟");
    expect(factsOf(x, undefined, true, now, copy).times).toHaveLength(1);
    expect(factsOf(x, undefined, false, now, copy).times[1]).toBe("坏了 19 分钟");
    expect(factsOf(x, chain, false, now, copy).dragged).toBe("牵连 a、b、c 等 4 个");
  });
  it("经过里的开始与好了也是这一段；中间好过又坏的不换", () => {
    const moments = [{ kind: "started", at: x.startedAt }, { kind: "recovered", at: "2026-01-08T03:19:00Z" }] as IncidentDetail["moments"];
    expect(momentsWithSpan(moments, ownSpan(x, chain), 1).map((m) => m.at)).toEqual(["2026-01-08T03:01:00Z", "2026-01-08T03:11:00Z"]);
    expect(momentsWithSpan(moments, ownSpan(x, chain), 2)[0].at).toBe(x.startedAt);
  });
});
