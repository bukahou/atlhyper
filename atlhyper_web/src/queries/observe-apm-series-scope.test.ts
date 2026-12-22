/**
 * 日志页对照的服务时序按日志的筛选范围查：命名空间与环境进查询键与请求（env 省略 = 全部环境，空串 = 未标环境），
 * 不同范围各发一次请求，回到看过的范围用缓存。
 */
import { QueryClient } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";

const request = vi.hoisted(() => ({ get: vi.fn(async () => ({ data: { data: { points: [] } } })) }));
vi.mock("@/api/request", () => request);

import { apmServiceSeriesQuery } from "./observe-apm";

const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
afterEach(() => client.clear());

it("五种范围各一次请求，回到原范围用缓存", async () => {
  const scopes = [{ namespace: "shop" }, { namespace: "shop", env: "dev" }, { namespace: "shop", env: "prod" }, { namespace: "shop", env: "" }, { namespace: "other", env: "dev" }];
  for (const scope of [...scopes, scopes[1]]) await client.fetchQuery(apmServiceSeriesQuery("c1", "gateway", { since: "1h" }, scope));
  const sent = request.get.mock.calls.map((call) => (call as unknown[])[1]);
  expect(sent).toEqual(scopes.map((s) => ({ cluster_id: "c1", minutes: "60", ...s })));
});

it("不给范围时与以前一样（不带 namespace、env）", async () => {
  request.get.mockClear();
  await client.fetchQuery(apmServiceSeriesQuery("c1", "gateway", { since: "1h" }));
  expect((request.get.mock.calls[0] as unknown[])[1]).toEqual({ cluster_id: "c1", minutes: "60" });
});
