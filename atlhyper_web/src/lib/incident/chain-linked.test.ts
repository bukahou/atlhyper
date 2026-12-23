import { describe, expect, it } from "vitest";
import type { ChainLane } from "@/api/aiops";
import { zhIncidentGrouping } from "@/i18n/locales/incident-zh";
import { jaIncidentGrouping } from "@/i18n/locales/incident-ja";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { affectedLimitText } from "./affected";
import { calledByText, laneNameText, linkedLaneText, localRootText } from "./chain-linked";

const clock = (iso: string) => iso.slice(11, 16);
const base: ChainLane = {
  key: "lane-shop/pod/web-1", type: "pod", entity: { key: "shop/pod/web-1", kind: "pod", namespace: "shop", name: "web-1", present: true },
  metric: null, values: [], onsetIndex: null, delayFromRootSeconds: null, role: "context", marks: [], current: null, note: "no_signal", status: "ok", reason: "", peak: null, health: "quiet", linked: null,
};
const linked = { incidentId: "", state: "", severity: "", startedAt: null, comparedBy: "" as const, via: "", viaName: "", viaEnvironment: "", edge: "", source: "", failedCalls: null, peakErrorPct: null, more: 0 };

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
  it("受影响那一起没存下信号：写开立时刻并说明先后按两起的开立时刻比", () => {
    const opened = linkedLaneText({ ...base, role: "impacted", note: "linked", linked: { ...linked, incidentId: "inc-2", startedAt: "2026-01-01T12:04:00Z", comparedBy: "opening" } }, incidentsZh.chain.linked, zhIncidentGrouping, clock);
    expect(opened?.note).toBe("12:04 开立（没存下信号，先后按两起的开立时刻比）");
    const onset = linkedLaneText({ ...base, role: "impacted", note: "linked", linked: { ...linked, incidentId: "inc-2", startedAt: "2026-01-01T12:04:00Z", comparedBy: "onset" } }, incidentsZh.chain.linked, zhIncidentGrouping, clock);
    expect(onset?.note).toBe("12:04 开始");
  });
  it("合成的一行：后端给的数填进去，没有对象", () => {
    const more = linkedLaneText({ ...base, type: "more", role: "impacted_more", linked: { ...linked, more: 30 } }, incidentsZh.chain.linked, zhIncidentGrouping, clock);
    expect(more).toEqual({ tag: null, name: "另有 30 起受影响的事件", what: "", note: "", incidentId: null });
    expect(linkedLaneText({ ...base, type: "more", role: "affected_more", linked: { ...linked, more: 3 } }, incidentsJa.chain.linked, jaIncidentGrouping, clock)?.name).toBe("ほかに巻き添え 3 件");
  });
  it("被连带的服务：经哪个对象、失败次数、峰值与首次，与详情一栏同一套说法", () => {
    const gw = linkedLaneText(
      { ...base, type: "service", entity: { ...base.entity, key: "shop/service/gateway", kind: "service", name: "gateway" }, role: "affected",
        linked: { ...linked, via: "shop/service/checkout", viaName: "checkout", edge: "calls", source: "caller_edge", failedCalls: 27, peakErrorPct: 4.4, startedAt: "2026-01-01T12:00:10Z" } },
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

// 故障链左栏放得下的宽度（pages.css：.chain 左栏最宽 230px、紧凑版 190px，减去左右内边距）。小字 11.5px、名字 13px，不换行、超出就省略号。
// 估宽：全角（汉字、假名、全角标点）按 1 个字号宽，其余按 0.6 个字号宽（偏宽地估）
const LEFT = { full: 230 - 28, compact: 190 - 16 };
const textWidth = (text: string, px: number) => [...text].reduce((w, ch) => w + (/[\u3000-\u9fff\uff00-\uffef]/.test(ch) ? 1 : 0.6) * px, 0);

describe("故障链左栏的角色说法放得下（中日文）", () => {
  const langs = [
    ["zh", incidentsZh, zhIncidentGrouping],
    ["ja", incidentsJa, jaIncidentGrouping],
  ] as const;
  for (const [lang, ui, g] of langs) {
    const c = ui.chain.linked;
    const role = (r: ChainLane["role"], more = 0) =>
      linkedLaneText({ ...base, type: more ? "more" : "service", role: r, note: "linked", linked: { ...linked, incidentId: "inc-1", startedAt: "2026-01-01T12:00:00Z", more } }, c, g, clock)!;
    it(`${lang}：源头事件、受影响的一行的小字，带上类型（紧凑版）或曲线名（事件页）都放得下`, () => {
      for (const r of ["linked_root", "impacted"] as const) {
        const what = role(r).what;
        expect(textWidth([ui.subjectType.service, what].join(" · "), 11.5), `${r}：${what}`).toBeLessThanOrEqual(LEFT.compact);
        expect(textWidth([ui.chain.metric["service.p95"], what].join(" · "), 11.5), `${r}：${what}`).toBeLessThanOrEqual(LEFT.full);
      }
    });
    it(`${lang}：合成的「另有 N」一行（名字一栏）在紧凑版里放得下`, () => {
      for (const r of ["impacted_more", "affected_more"] as const) {
        const name = role(r, 99).name!;
        expect(textWidth(name, 13), name).toBeLessThanOrEqual(LEFT.compact);
      }
    });
  }
});

describe("affectedLimitText", () => {
  it("到了上限写一句，没到为空串（改版前的事件为 null）", () => {
    expect(affectedLimitText(200, zhIncidentGrouping)).toBe("只记了前 200 个（到了上限，之后的对象没记上）");
    expect(affectedLimitText(null, zhIncidentGrouping)).toBe("");
    expect(affectedLimitText(undefined, jaIncidentGrouping)).toBe("");
  });
});

describe("laneNameText / calledByText", () => {
  const dep: ChainLane = {
    ...base, key: "lane-dep-shop/service/checkout@prod", type: "dependency",
    entity: { key: "shop/service/checkout@prod", kind: "service", namespace: "shop", name: "checkout", environment: "prod", present: true },
    via: "shop/gateway@prod", viaName: "gateway", viaEnvironment: "prod",
  };
  it("依赖行：名字与环境按说法拼，不显示节点 Id 或实体键", () => {
    expect(laneNameText(dep, zhIncidentGrouping)).toBe("checkout（prod）");
    expect(calledByText(dep, incidentsZh.chain.calledBy, zhIncidentGrouping)).toBe(incidentsZh.chain.calledBy.replace("{via}", "gateway（prod）"));
  });
  it("没报环境（含对话里存下的旧图没有这两项）：只有名字", () => {
    expect(laneNameText(base, zhIncidentGrouping)).toBe("web-1");
    const old = { ...dep, entity: { ...dep.entity, environment: undefined }, viaName: "gateway", viaEnvironment: undefined };
    expect(laneNameText(old, zhIncidentGrouping)).toBe("checkout");
    expect(calledByText(old, incidentsZh.chain.calledBy, zhIncidentGrouping)).toBe(incidentsZh.chain.calledBy.replace("{via}", "gateway"));
    expect(calledByText(base, incidentsZh.chain.calledBy, zhIncidentGrouping)).toBe("");
  });
  it("被连带的服务带环境：环境由后端给", () => {
    const gw = linkedLaneText(
      { ...base, type: "service", entity: { ...base.entity, key: "shop/service/gateway@prod", kind: "service", name: "gateway", environment: "prod" }, role: "affected",
        linked: { ...linked, via: "shop/service/checkout", viaName: "checkout", edge: "calls", source: "caller_edge", failedCalls: 1, peakErrorPct: null, startedAt: null } },
      incidentsZh.chain.linked, zhIncidentGrouping, clock);
    expect(gw?.what).toBe("没开事件 · 经 checkout · 调用");
  });
});
