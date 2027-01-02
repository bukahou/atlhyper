import { beforeEach, describe, expect, it, vi } from "vitest";
import { UnreadableResponse } from "@/lib/unreadable";

const { getMock } = vi.hoisted(() => ({ getMock: vi.fn() }));
vi.mock("@/api/request", async (original) => ({ ...(await original<typeof import("@/api/request")>()), get: getMock }));

import { incidentPageQuery } from "./aiops";

type Fetch = (ctx: { signal?: AbortSignal }) => Promise<{ incidents: unknown[]; total: number; plannedRepeats: unknown[]; causesHidden: boolean }>;
const run = (opts: ReturnType<typeof incidentPageQuery>) => (opts.queryFn as unknown as Fetch)({});

describe("事件列表与计划内的中断", () => {
  beforeEach(() => getMock.mockReset().mockResolvedValue({ data: { data: [{ id: "inc-1" }], total: 7, plannedRepeats: [{ times: 4 }] } }));

  it("默认不列计划内的（首页那几行同一个查询），收成的几行由后端给", async () => {
    const page = await run(incidentPageQuery("cluster-a", 3));
    expect(getMock.mock.calls[0][1]).toMatchObject({ cluster_id: "cluster-a", limit: 3, grouped: true, expected: "exclude" });
    expect(page).toMatchObject({ total: 7, plannedRepeats: [{ times: 4 }] });
  });
  it("展开的那一段只列计划内的，筛选条件照带", async () => {
    await run(incidentPageQuery("cluster-a", 50, "active", "only"));
    expect(getMock.mock.calls[0][1]).toMatchObject({ phase: "active", expected: "only" });
  });
  it("该有的几行没给：按没取到，不当成没有", async () => {
    getMock.mockResolvedValue({ data: { data: [], total: 0 } });
    await expect(run(incidentPageQuery("cluster-a", 50))).rejects.toThrow(UnreadableResponse);
  });
});
