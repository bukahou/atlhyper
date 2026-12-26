import { QueryClient, type MutationOptions } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({ approvePlan: vi.fn(), keepPlan: vi.fn(), withdrawPlan: vi.fn(), listPlans: vi.fn() }));
vi.mock("@/api/plans", () => api);

import { capacityKeys, planKeys } from "./keys";
import { approvePlanMutation, keepPlanMutation, withdrawPlanMutation } from "./plans";

const incident = planKeys.incident("c1", "inc-1");
const rightsizing = capacityKeys.rightsizing("c1");

function run(options: MutationOptions<unknown, Error, string>) {
  const client = new QueryClient();
  client.setQueryData(incident, { cached: true });
  client.setQueryData(rightsizing, { cached: true });
  const done = client.getMutationCache().build(client, options).execute("plan-1").catch(() => undefined);
  return done.then(() => ({ plans: client.getQueryState(incident)?.isInvalidated, capacity: client.getQueryState(rightsizing)?.isInvalidated }));
}

describe("批准 / 只要方案之后重取哪些", () => {
  beforeEach(() => vi.clearAllMocks());
  const actions = [
    ["批准", () => approvePlanMutation(), api.approvePlan],
    ["只要方案", () => keepPlanMutation(), api.keepPlan],
    ["撤回", () => withdrawPlanMutation(), api.withdrawPlan],
  ] as const;

  it.each(actions)("%s 从容量页生成的方案：容量建议跟着重取", async (_name, options, call) => {
    call.mockResolvedValue({ id: "plan-1", clusterId: "c1", source: "capacity" });
    expect(await run(options() as MutationOptions<unknown, Error, string>)).toEqual({ plans: true, capacity: true });
  });

  it.each(actions)("%s 调查给的方案：只重取方案", async (_name, options, call) => {
    call.mockResolvedValue({ id: "plan-1", clusterId: "c1", source: "investigation" });
    expect(await run(options() as MutationOptions<unknown, Error, string>)).toEqual({ plans: true, capacity: false });
  });

  it.each(actions)("%s 被拒（可能已作废）：两样都重取", async (_name, options, call) => {
    call.mockRejectedValue(new Error("409"));
    expect(await run(options() as MutationOptions<unknown, Error, string>)).toEqual({ plans: true, capacity: true });
  });
});
