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
