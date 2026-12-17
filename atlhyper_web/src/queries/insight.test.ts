import { QueryClient } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

const api = vi.hoisted(() => ({ getInsight: vi.fn() }));
vi.mock("@/api/insight", () => api);

import { insightQuery } from "./insight";

describe("insightQuery 服务详情带环境", () => {
  beforeEach(() => {
    api.getInsight.mockReset();
    api.getInsight.mockResolvedValue({ data: {} });
  });

  it("给了环境（含空串 = 未标环境）就转给接口并进键；不给时不带", async () => {
    const client = new QueryClient();
    const range = { since: "15m" };
    const none = insightQuery("service", "c1", "shop/checkout", true, range);
    const unlabeled = insightQuery("service", "c1", "shop/checkout", true, range, { env: "" });
    const prod = insightQuery("service", "c1", "shop/checkout", true, range, { env: "prod" });
    expect(new Set([JSON.stringify(none.queryKey), JSON.stringify(unlabeled.queryKey), JSON.stringify(prod.queryKey)]).size).toBe(3);

    await client.fetchQuery(none);
    await client.fetchQuery(unlabeled);
    await client.fetchQuery(prod);
    expect(api.getInsight.mock.calls[0][6]).toBeUndefined();
    expect(api.getInsight.mock.calls[1][6]).toEqual({ env: "" });
    expect(api.getInsight.mock.calls[2][6]).toEqual({ env: "prod" });
  });
});
