import { beforeEach, describe, expect, it, vi } from "vitest";
import { UnreadableResponse } from "@/lib/unreadable";

const request = vi.hoisted(() => ({ post: vi.fn(), get: vi.fn() }));
vi.mock("./request", () => request);

import { listPlans, listUnverifiedPlans } from "./plans";

const plan = { id: "plan-1", previousUnverified: [{ planId: "plan-0" }], facts: { execution: "confirmed" }, steps: [{ status: "proposed", unmet: [{ metric: "service.p99_ms" }] }] };

describe("方案清单", () => {
  beforeEach(() => request.get.mockReset());

  it("主控给的原样用", async () => {
    request.get.mockResolvedValue({ data: { plans: [plan], leftover: [], finishedOmitted: 2 } });
    expect(await listPlans("c1", "inc-1")).toEqual({ plans: [plan], leftover: [], finishedOmitted: 2 });
  });

  it("待核实的由主控挑：带上参数，给哪几份就是哪几份", async () => {
    request.get.mockResolvedValue({ data: { plans: [plan], leftover: [], finishedOmitted: 0 } });
    expect(await listUnverifiedPlans("c1")).toEqual([plan]);
    expect(request.get.mock.calls[0][1]).toEqual({ cluster_id: "c1", needs_verification: true });
  });

  it("该有的清单没给：按没取到，不当成没有", async () => {
    request.get.mockResolvedValue({ data: { plans: [plan] } });
    await expect(listPlans("c1", "inc-1")).rejects.toThrow(UnreadableResponse);
    request.get.mockResolvedValue({ data: {} });
    await expect(listUnverifiedPlans("c1")).rejects.toThrow(UnreadableResponse);
  });
});
