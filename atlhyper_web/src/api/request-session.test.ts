import { describe, expect, it, vi, beforeEach } from "vitest";
import type { AxiosAdapter, InternalAxiosRequestConfig } from "axios";

const ensure = vi.fn();
const recover = vi.fn();
vi.mock("./session", () => ({ session: { ensure: () => ensure(), recover: () => recover() }, SESSION_EXPIRED_CODE: "session_expired" }));

// node 环境里 typeof window === "undefined"：给一个空对象，让拦截器走浏览器那一支
(globalThis as { window?: unknown }).window = globalThis;
const { default: request } = await import("./request");

/** 依次给出响应的假适配器，记下每次请求带的 Authorization */
function adapterOf(statuses: Array<[number, object]>) {
  const seen: string[] = [];
  const adapter: AxiosAdapter = async (config: InternalAxiosRequestConfig) => {
    seen.push(String(config.headers?.Authorization ?? ""));
    const [status, data] = statuses.shift() ?? [500, {}];
    const response = { data, status, statusText: "", headers: {}, config };
    if (status >= 400) throw Object.assign(new Error(`status ${status}`), { isAxiosError: true, config, response });
    return response;
  };
  return { adapter, seen };
}

beforeEach(() => {
  ensure.mockReset();
  recover.mockReset();
});

describe("请求带访问令牌；令牌失效时换一次再重发一次", () => {
  it("401 + session_expired：换到新令牌后重发，带的是新令牌", async () => {
    ensure.mockResolvedValueOnce("old").mockResolvedValueOnce("new");
    recover.mockResolvedValue("new");
    const { adapter, seen } = adapterOf([[401, { error: "x", code: "session_expired" }], [200, { ok: true }]]);
    const res = await request.get("/api/v2/user/list", { adapter });
    expect(res.data).toEqual({ ok: true });
    expect(seen).toEqual(["Bearer old", "Bearer new"]);
    expect(recover).toHaveBeenCalledTimes(1);
  });

  it("重发后还是 401：不再重发（只重发一次）", async () => {
    ensure.mockResolvedValue("t");
    recover.mockResolvedValue("t2");
    const { adapter, seen } = adapterOf([[401, { code: "session_expired" }], [401, { code: "session_expired" }]]);
    await expect(request.get("/x", { adapter })).rejects.toThrow();
    expect(seen).toHaveLength(2);
    expect(recover).toHaveBeenCalledTimes(1);
  });

  it("换不到（回到访客）：不重发；别的 401（没登录）不去换", async () => {
    ensure.mockResolvedValue(null);
    recover.mockResolvedValue(null);
    const a = adapterOf([[401, { code: "session_expired" }]]);
    await expect(request.get("/x", { adapter: a.adapter })).rejects.toThrow();
    expect(a.seen).toEqual([""]);
    const b = adapterOf([[401, { code: "login_required" }]]);
    recover.mockClear();
    await expect(request.get("/x", { adapter: b.adapter })).rejects.toThrow();
    expect(recover).not.toHaveBeenCalled();
  });
});
