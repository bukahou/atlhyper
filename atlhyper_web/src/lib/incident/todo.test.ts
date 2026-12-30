import { describe, expect, it } from "vitest";
import type { IncidentInvestigation } from "@/api/aiops";
import type { ActionPlan } from "@/api/plans";
import { todoOf } from "./todo";

const plan = (title: string, status: string) => ({ title, status }) as ActionPlan;
const inv = (over: object) => ({ conclusion: "found", proposals: [], findings: { codeFixes: [] }, ...over }) as unknown as IncidentInvestigation;
const proposal = (title: string) => ({ title, rationale: "" });

describe("怎么办要列哪几样", () => {
  it("一样都没有时是空的：还没查、查完没给建议、只剩做完了的方案", () => {
    expect(todoOf({ newUsual: null }, undefined, []).empty).toBe(true);
    expect(todoOf({ newUsual: null }, inv({}), [plan("a", "succeeded")]).empty).toBe(true);
  });

  it("建成了方案、在等人的不再列一遍；方案已经有结果的照旧列建议", () => {
    const x = inv({ proposals: [proposal("a"), proposal("b")] });
    expect(todoOf({ newUsual: null }, x, [plan("a", "proposed")]).proposals.map((p) => p.title)).toEqual(["b"]);
    expect(todoOf({ newUsual: null }, x, [plan("a", "rolled_back")]).proposals.map((p) => p.title)).toEqual(["a", "b"]);
    expect(todoOf({ newUsual: null }, inv({ proposals: [proposal("a")] }), [plan("a", "proposed")]).empty).toBe(true);
  });

  it("只有改代码的建议、只能认作新的平时，也算有要做的", () => {
    expect(todoOf({ newUsual: null }, inv({ findings: { codeFixes: [{ title: "x" }] } }), []).empty).toBe(false);
    expect(todoOf({ newUsual: {} as never }, undefined, []).empty).toBe(false);
  });
});
