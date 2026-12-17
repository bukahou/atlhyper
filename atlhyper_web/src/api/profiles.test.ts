import { describe, expect, it, vi } from "vitest";

const request = vi.hoisted(() => ({ post: vi.fn(), get: vi.fn() }));
vi.mock("./request", () => request);

import { captureProfile } from "./profiles";

describe("captureProfile", () => {
  it("等得比网关的写超时（60 秒）久：30 秒的 CPU 剖析不被前端先断开", async () => {
    request.post.mockResolvedValue({ data: { id: "p1" } });
    await captureProfile({ clusterId: "c1", namespace: "shop", service: "api", pod: "api-0", kind: "cpu", seconds: 30 } as never);
    const timeout = request.post.mock.calls[0][3];
    expect(timeout).toBeGreaterThan(60_000);
  });
});

describe("能抓的 Pod 与抓过的列表按页面选的环境取", () => {
  it("带了环境（含空串 = 未标环境）才传 env；不带时与以前一样不传", async () => {
    const { getProfileTargets, listProfiles } = await import("./profiles");
    request.get.mockResolvedValue({ data: {} });
    await getProfileTargets({ clusterId: "c1", namespace: "shop", service: "api", env: "prod" });
    await listProfiles({ clusterId: "c1", namespace: "shop", service: "api", env: "" });
    await listProfiles({ clusterId: "c1", namespace: "shop", service: "api" });
    expect(request.get.mock.calls[0][1]).toEqual({ cluster_id: "c1", namespace: "shop", service: "api", env: "prod" });
    expect(request.get.mock.calls[1][1]).toEqual({ cluster_id: "c1", namespace: "shop", service: "api", env: "" });
    expect(request.get.mock.calls[2][1]).toEqual({ cluster_id: "c1", namespace: "shop", service: "api" });
  });
});
