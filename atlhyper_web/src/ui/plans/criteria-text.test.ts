import { describe, expect, it } from "vitest";
import type { ActionPlan } from "@/api/plans";
import { incidentsJa } from "@/i18n/locales/ui-incidents-ja";
import { incidentsZh } from "@/i18n/locales/ui-incidents-zh";
import { criteriaLines, criteriaNotes, watchText } from "./criteria-text";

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
