import { describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({ listGenAICalls: vi.fn(), getGenAIUses: vi.fn() }));
vi.mock("@/api/genai", async (importOriginal) => ({ ...(await importOriginal<typeof import("@/api/genai")>()), ...api }));

import { genaiCallsQuery, genaiUsesQuery } from "./genai";

const range = { key: "1h", resolve: () => ({ from: "2026-12-04T00:00:00Z", to: "2026-12-04T01:00:00Z" }) };
const run = async (opts: { queryFn?: unknown }) => (opts.queryFn as (ctx: { signal: AbortSignal }) => Promise<unknown>)({ signal: new AbortController().signal });

describe("AI 应用的取数", () => {
  it("最近的调用与汇总同一套筛选：命名空间、服务、模型都带上；空的不带", async () => {
    api.listGenAICalls.mockResolvedValue({ items: [] });
    await run(genaiCallsQuery("c1", range, { namespace: "team-b", service: "worker", model: "m2" }, "", true));
    expect(api.listGenAICalls.mock.calls[0][1]).toEqual({ ...range.resolve(), namespace: "team-b", service: "worker", model: "m2", limit: 50 });
    await run(genaiCallsQuery("c1", range, { namespace: "", service: "", model: "" }, "", true));
    expect(api.listGenAICalls.mock.calls[1][1]).toEqual({ ...range.resolve(), limit: 50 });
  });

  it("汇总带命名空间", async () => {
    api.getGenAIUses.mockResolvedValue({ insight: {}, items: [], summary: {} });
    await run(genaiUsesQuery("c1", range, { namespace: "team-b", service: "worker", model: "" }, "Asia/Tokyo"));
    expect(api.getGenAIUses.mock.calls[0][2]).toEqual({ namespace: "team-b", service: "worker", model: "" });
  });

  it("筛选不同是不同的查询", () => {
    const a = genaiCallsQuery("c1", range, { namespace: "team-a", service: "worker", model: "" }, "", true).queryKey;
    const b = genaiCallsQuery("c1", range, { namespace: "team-b", service: "worker", model: "" }, "", true).queryKey;
    const c = genaiCallsQuery("c1", range, { namespace: "team-a", service: "worker", model: "m2" }, "", true).queryKey;
    expect(a).not.toEqual(b);
    expect(a).not.toEqual(c);
  });
});
