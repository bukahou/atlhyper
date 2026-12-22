import { beforeEach, describe, expect, it, vi } from "vitest";

const request = vi.hoisted(() => ({ post: vi.fn(), get: vi.fn() }));
vi.mock("./request", () => request);

import { listPlans, listUnverifiedPlans } from "./plans";

const step = { at: "2026-12-01T06:00:00Z", status: "proposed" };
/** 旧版主控给的方案：没有待核实、依据、执行与达标分开说这几项 */
const older = { id: "plan-1", steps: [step] };

describe("换版那一会儿：旧版主控给的方案", () => {
  beforeEach(() => request.get.mockReset());

  it("不认「只要待核实的」、把方案全给出来时，只留待核实的", async () => {
    request.get.mockResolvedValue({ data: { plans: [older, { ...older, id: "plan-2", needsVerification: "" }, { ...older, id: "plan-3", needsVerification: "result_unknown" }] } });
    expect((await listUnverifiedPlans("c1")).map((p) => p.id)).toEqual(["plan-3"]);
  });

  it("缺的几项当作没有，别的照给", async () => {
    request.get.mockResolvedValue({ data: { plans: [older] } });
    const { plans, leftover } = await listPlans("c1", "inc-1");
    expect(leftover).toEqual([]);
    expect(plans).toMatchObject([{ id: "plan-1", previousUnverified: [], facts: { execution: "" }, steps: [{ status: "proposed", unmet: [] }] }]);
  });

  it("这一版主控给的原样保留", async () => {
    const plan = { id: "plan-1", previousUnverified: [{ planId: "plan-0" }], facts: { execution: "confirmed" }, steps: [{ ...step, unmet: [{ metric: "service.p99_ms" }] }] };
    request.get.mockResolvedValue({ data: { plans: [plan], leftover: [], finishedOmitted: 2 } });
    expect(await listPlans("c1", "inc-1")).toEqual({ plans: [plan], leftover: [], finishedOmitted: 2 });
  });
});
