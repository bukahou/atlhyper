import { describe, expect, it } from "vitest";
import type { ActionPlan } from "@/api/plans";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { criteriaLines, criteriaNotes, planUnmet, unmetText, watchText } from "./criteria-text";

type Criterion = ActionPlan["criteria"][number];
const c = (over: Partial<Criterion>): Criterion => ({ metric: "workload.available", entityKey: "data/deployment/db", op: "gte", value: 1, source: "default", service: "", baseline: 0, minSamples: 0, ...over });
const plan = (over: Partial<ActionPlan>): ActionPlan => ({ criteria: [], watchSeconds: 600, watchFrom: "executed", criteriaNote: "", ...over }) as ActionPlan;

describe("criteriaLines", () => {
  it("每条条件写成话：服务指标带服务名、阈值与平时值（单位按指标），后端定的最少请求数也写出", () => {
    const p = plan({
      watchFrom: "rollout_done",
      criteria: [
        c({}),
        c({ metric: "workload.restarts", op: "lte", value: 0 }),
        c({ metric: "workload.oom_kills", op: "eq", value: 0, source: "incident" }),
        c({ metric: "service.p99_ms", entityKey: "data/service/db-api", op: "lte", value: 260, source: "incident", service: "db-api", baseline: 200, minSamples: 30 }),
        c({ metric: "service.error_rate", entityKey: "data/service/db-api", op: "lte", value: 0.016, source: "incident", service: "db-api", baseline: 0.001, minSamples: 30 }),
      ],
    });
    const zh = criteriaLines(p, incidentsZh.plans);
    expect(zh).toEqual([
      "副本全部可用",
      "期间没有容器被终止",
      "期间没有容器因内存超限被终止",
      "db-api 的 P99 延迟回到平时范围以内（≤ 260 毫秒，平时约 200 毫秒）",
      "db-api 的错误率回到平时范围以内（≤ 1.6%，平时约 0.1%）",
    ]);
    expect(criteriaNotes(p, incidentsZh.plans)).toEqual(["判定窗口里请求少于 30 个时记「数据不够」，不改回"]);
    const ja = [...criteriaLines(p, incidentsJa.plans), ...criteriaNotes(p, incidentsJa.plans)];
    expect(ja).toHaveLength(6);
    for (const line of [...zh, ...ja]) expect(line).not.toMatch(/[{}]/);
  });

  it("这次不判服务指标时照实写原因", () => {
    expect(criteriaNotes(plan({ criteria: [c({})], criteriaNote: "baseline_cold" }), incidentsZh.plans)).toEqual(["这个服务还没有平时的数，延迟 / 错误率这次不判，只看副本与重启"]);
    expect(criteriaNotes(plan({ criteria: [c({})], criteriaNote: "no_service" }), incidentsJa.plans)).toHaveLength(1);
    expect(criteriaNotes(plan({ criteria: [c({})] }), incidentsZh.plans)).toEqual([]);
  });
});

describe("watchText", () => {
  it("按后端给的起算方式写「盯 N 分钟」", () => {
    expect(watchText(plan({}), incidentsZh.plans)).toBe("执行后盯 10 分钟");
    expect(watchText(plan({ watchFrom: "rollout_done" }), incidentsZh.plans)).toBe("滚动完成后盯 10 分钟");
  });
});

describe("unmetText", () => {
  type Unmet = ActionPlan["steps"][number]["unmet"][number];
  const u = (over: Partial<Unmet>): Unmet => ({ metric: "service.p99_ms", entityKey: "shop/service/checkout", service: "checkout", op: "lte", value: 260, actual: 2000, samples: 500, outcome: "not_met", ...over });
  const step = (status: string, unmet: Unmet[]) => ({ at: "2026-12-01T00:00:00Z", status, actor: "atlhyper", commandId: "", code: "" as const, unmet, note: "", takenOver: null });

  it("几个服务各判各的：写清是哪个服务、读到多少、要多少；没法判的写原因，中日文都有", () => {
    const list = [
      u({}),
      u({ metric: "service.error_rate", service: "payment", value: 0.016, actual: 0.2 }),
      u({ service: "cart", actual: 90, samples: 5, outcome: "too_few" }),
      u({ service: "stock", actual: null, samples: 0, outcome: "no_data" }),
      u({ metric: "workload.available", service: "", value: 1, actual: 0.5 }),
      u({ metric: "workload.oom_kills", service: "", value: 0, actual: 0, outcome: "partial" }),
    ];
    const zh = unmetText(list, incidentsZh.plans);
    expect(zh).toBe("没算达标的：checkout 的 P99 延迟 2000 毫秒（要 ≤ 260 毫秒）、payment 的错误率 20%（要 ≤ 1.6%）、cart 的 P99 延迟没法判（只有 5 个请求）、stock 的 P99 延迟读不到、可用副本只有期望的 50%、内存超限记录看不全。");
    const ja = unmetText(list, incidentsJa.plans);
    for (const name of ["checkout", "payment", "cart", "stock"]) expect(ja).toContain(name);
    expect(ja).not.toMatch(/[{}]/);
    expect(unmetText([], incidentsZh.plans)).toBe("");
  });

  it("取下结论的那一步", () => {
    const p = plan({ steps: [step("watching", []), step("rolling_back", [u({})]), step("rolled_back", [])] });
    expect(planUnmet(p)).toHaveLength(1);
    expect(planUnmet(plan({ steps: [step("succeeded", [])] }))).toEqual([]);
  });
});
