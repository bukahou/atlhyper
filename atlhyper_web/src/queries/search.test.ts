import { QueryClient, QueryObserver } from "@tanstack/react-query";
import { describe, expect, it } from "vitest";
import { MAX_SEARCH_QUERY, searchQuery } from "./search";

const hits = (q: string) => ({ hits: [{ label: q }], truncated: false, unavailable: [] });

describe("⌘K 搜索", () => {
  it("换搜索词时先留着上一次的结果", async () => {
    const client = new QueryClient();
    const obs = new QueryObserver(client, { ...searchQuery("c1", "gateway"), queryFn: async () => hits("gateway") } as never);
    const off = obs.subscribe(() => {});
    await client.fetchQuery({ ...searchQuery("c1", "gateway"), queryFn: async () => hits("gateway") } as never);
    obs.setOptions({ ...searchQuery("c1", "gatewa"), queryFn: () => new Promise(() => {}) } as never);
    expect(obs.getCurrentResult().data).toEqual(hits("gateway"));
    off();
  });

  it("超过上限时不发请求，也不显示上一次的结果", async () => {
    const client = new QueryClient();
    const obs = new QueryObserver(client, { ...searchQuery("c1", "gateway"), queryFn: async () => hits("gateway") } as never);
    const off = obs.subscribe(() => {});
    await client.fetchQuery({ ...searchQuery("c1", "gateway"), queryFn: async () => hits("gateway") } as never);
    const long = "x".repeat(MAX_SEARCH_QUERY + 1);
    obs.setOptions({ ...searchQuery("c1", long), queryFn: async () => hits(long) } as never);
    const r = obs.getCurrentResult();
    expect(r.fetchStatus).toBe("idle");
    expect(r.data).toBeUndefined();
    off();
  });
});
