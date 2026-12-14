import { describe, expect, it } from "vitest";
import type { ChainLane } from "@/api/aiops";
import { zhIncidentGrouping } from "@/i18n/locales/incident-zh";
import { jaIncidentGrouping } from "@/i18n/locales/incident-ja";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { affectedLimitText } from "./affected";
import { linkedLaneText, localRootText } from "./chain-linked";

const clock = (iso: string) => iso.slice(11, 16);
const base: ChainLane = {
  key: "lane-shop/pod/web-1", type: "pod", entity: { key: "shop/pod/web-1", kind: "pod", namespace: "shop", name: "web-1", present: true },
  metric: null, values: [], onsetIndex: null, delayFromRootSeconds: null, role: "context", marks: [], current: null, note: "no_signal", status: "ok", reason: "", linked: null,
};
const linked = { incidentId: "", state: "", severity: "", startedAt: null, via: "", edge: "", source: "", failedCalls: null, peakErrorPct: null, more: 0 };

describe("linkedLaneText", () => {
  it("本事件自己的行：不按这里画", () => {
    expect(linkedLaneText(base, incidentsZh.chain.linked, zhIncidentGrouping, clock)).toBeNull();
  });
  it("源头事件、受影响的一起：标签按角色、开始时刻、给事件号", () => {
    const root = linkedLaneText({ ...base, role: "linked_root", note: "linked", linked: { ...linked, incidentId: "inc-root", startedAt: "2026-01-01T12:00:00Z" } }, incidentsZh.chain.linked, zhIncidentGrouping, clock);
    expect(root).toEqual({ tag: { text: "源头事件", tone: "crit" }, name: null, what: "这一起归到它下面", note: "12:00 开始", incidentId: "inc-root" });
    const hit = linkedLaneText({ ...base, role: "impacted", note: "linked", linked: { ...linked, incidentId: "inc-1", startedAt: "2026-01-01T12:01:00Z" } }, incidentsJa.chain.linked, jaIncidentGrouping, clock);
    expect(hit?.tag).toEqual({ text: "影響あり", tone: "warn" });
    expect(hit?.incidentId).toBe("inc-1");
  });
  it("合成的一行：后端给的数填进去，没有对象", () => {
    const more = linkedLaneText({ ...base, type: "more", role: "impacted_more", linked: { ...linked, more: 30 } }, incidentsZh.chain.linked, zhIncidentGrouping, clock);
    expect(more).toEqual({ tag: null, name: "另有 30 起受影响的事件", what: "", note: "", incidentId: null });
    expect(linkedLaneText({ ...base, type: "more", role: "affected_more", linked: { ...linked, more: 3 } }, incidentsJa.chain.linked, jaIncidentGrouping, clock)?.name).toBe("巻き添えの対象がほかに 3 件");
  });
  it("被连带的服务：经哪个对象、失败次数、峰值与首次，与详情一栏同一套说法", () => {
    const gw = linkedLaneText(
      { ...base, type: "service", entity: { ...base.entity, key: "shop/service/gateway", kind: "service", name: "gateway" }, role: "affected",
        linked: { ...linked, via: "shop/service/checkout", edge: "calls", source: "caller_edge", failedCalls: 27, peakErrorPct: 4.4, startedAt: "2026-01-01T12:00:10Z" } },
      incidentsZh.chain.linked, zhIncidentGrouping, clock);
    expect(gw).toEqual({ tag: { text: "被连带", tone: "acc" }, name: null, what: "没开事件 · 经 checkout · 调用", note: "调它失败 27 次 · 峰值错误率 4.4% · 12:00 起", incidentId: null });
  });
  it("组员页本事件原本的源头一环：叫这一起的起点", () => {
    expect(localRootText(incidentsZh.chain.linked)).toEqual({ tag: { text: "这一起的起点", tone: "warn" }, relation: "这一起的起点" });
  });
  it("中日文的键齐全", () => {
    expect(Object.keys(incidentsJa.chain.linked).sort()).toEqual(Object.keys(incidentsZh.chain.linked).sort());
    expect(incidentsZh.chain.metric["call.error_rate"]).toBeTruthy();
    expect(incidentsJa.chain.metric["call.error_rate"]).toBeTruthy();
    expect(incidentsJa.evidence.recorded).toBeTruthy();
  });
});

describe("affectedLimitText", () => {
  it("到了上限写一句，没到为空串（改版前的事件为 null）", () => {
    expect(affectedLimitText(200, zhIncidentGrouping)).toBe("只记了前 200 个（到了上限，之后的对象没记上）");
    expect(affectedLimitText(null, zhIncidentGrouping)).toBe("");
    expect(affectedLimitText(undefined, jaIncidentGrouping)).toBe("");
  });
});
